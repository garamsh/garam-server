package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What is said about a Cowork page (garam ADR-0379, ADR-0383), on the
// page's own routes, on a shared personal page's as its owner, and on
// what a share names as its recipient, a person or a registered bot.

// errMentionRefused is a bot that may not send messages mentioning
// someone it had not.
var errMentionRefused = errorx.New(errorx.KindPermissionDenied,
	"the comment newly mentions someone, which needs iam:message.send")

// commenter is who acts on the comments of what.
type commenter struct {
	on document.CommentsOn
	// c is who the policy service is asked about, in the organization of
	// the page or, on a copy, of the bot. A person on a copy has none.
	c   *caller
	who *user.User
}

func (w commenter) id() string { return w.who.GRN.String() }

// onPage is the caller on a page of the organization, who holds action
// on it: a member, or a registered bot as itself.
func (s *Server) onPage(r *http.Request, orgSlug apigen.Org, id, action string) (commenter, error) {
	c, err := s.coworkOn(r, orgSlug, action, id, s.actor)
	if err != nil {
		return commenter{}, err
	}
	return commenter{on: document.CommentsOn{Org: c.org, Node: id}, c: c, who: c.user}, nil
}

// onCopy is the owner of a copy.
func (s *Server) onCopy(r *http.Request, source string) (commenter, error) {
	me, err := s.sharee(r)
	if err != nil {
		return commenter{}, err
	}
	return commenter{on: document.CommentsOn{Owner: me.id(), Source: source}, who: me.who}, nil
}

// onShare is the recipient of a share. A page of an organization is then
// that page, on which the policy service lets them take action or does
// not (ADR-0373), and every share of a copy reads and comments.
func (s *Server) onShare(r *http.Request, recipient sharee, share, action string) (commenter, error) {
	on, err := s.cowork.ShareOn(r.Context(), recipient.id(), share)
	if err != nil {
		return commenter{}, err
	}
	w := commenter{on: on, who: recipient.who}
	if on.Node != "" {
		w.c = &caller{org: on.Org, user: recipient.who}
		if err := s.mayOn(r, w.c, on.Node, action); err != nil {
			return w, err
		}
		return w, s.requireCowork(r.Context(), on.Org)
	}
	if isRegisteredBot(recipient.who) {
		w.c = &caller{org: orgGRN(recipient.who.GRN.Organization), user: recipient.who}
	}
	return w, nil
}

func (s *Server) onMyShare(r *http.Request, share, action string) (commenter, error) {
	me, err := s.sharee(r)
	if err != nil {
		return commenter{}, err
	}
	return s.onShare(r, me, share, action)
}

func (s *Server) onBotShare(r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share, action string) (commenter, error) {
	me, err := s.sharingBot(r, orgSlug, bot, action)
	if err != nil {
		return commenter{}, err
	}
	return s.onShare(r, me, share, action)
}

// mayReadComments refuses unless w may read what is said, within what a
// delegated token was asked for. A copy is read by whoever reaches it.
func (s *Server) mayReadComments(r *http.Request, w commenter) error {
	if w.on.Node != "" {
		return s.mayOn(r, w.c, w.on.Node, org.ActionDocumentRead)
	}
	return requireScope(w.who, org.ActionDocumentRead)
}

// managesComments is whether w deletes what others said: on a page who
// holds document.manage, within what a delegated token was asked for,
// and on a copy its owner.
func (s *Server) managesComments(r *http.Request, w commenter) (bool, error) {
	if w.on.Node == "" {
		return w.on.Share == "", nil
	}
	if requireScope(w.who, org.ActionDocumentManage) != nil {
		return false, nil
	}
	return s.manages(r, w.c, w.on.Node)
}

// counts counts a bot's write.
func (s *Server) counts(r *http.Request, w commenter) error {
	if w.c == nil {
		return nil
	}
	return s.admitBot(r.Context(), w.c)
}

// tellRounds is how often a comment is written again for people it turned
// out to tell. Each round asks about whoever joined the conversation
// since the last.
const tellRounds = 4

// tells runs write with what the policy service answers about those the
// comment tells. No transaction waits for that service, so the write
// says whom it was not asked about, and is run again.
func (s *Server) tells(r *http.Request, w commenter, body string, write func(document.CommentTelling) (document.Comment, error)) (document.Comment, error) {
	refused, err := s.refusedMentions(r, w, document.NewMentions(w.id(), "", body))
	if err != nil {
		return document.Comment{}, err
	}
	t := document.CommentTelling{Readers: map[string]bool{}, Refused: refused}
	for range tellRounds {
		out, err := write(t)
		var unasked *document.UnaskedReadersError
		if !errors.As(err, &unasked) {
			return out, err
		}
		if err := s.askReaders(r, w, unasked.Who, t.Readers); err != nil {
			return document.Comment{}, err
		}
	}
	return document.Comment{}, errorx.New(errorx.KindAborted, "others wrote in the conversation meanwhile: try again")
}

// refusedMentions is why a bot may not mention each of whom: a comment
// that mentions someone reaches them as a message does, so it takes
// iam:message.send. The action is of a message to a bot, so for a person
// it is asked on the bot itself. A person mentions whom they like, and
// an errand's token holds no such action.
func (s *Server) refusedMentions(r *http.Request, w commenter, whom []string) (map[string]error, error) {
	if w.who.Errand == nil && !isRegisteredBot(w.who) || len(whom) == 0 {
		return nil, nil
	}
	out := make(map[string]error, len(whom))
	if scoped(w.who) {
		if err := requireScope(w.who, message.ActionSend); err != nil {
			for _, who := range whom {
				out[who] = err
			}
			return out, nil
		}
	}
	questions := make([]policydecision.Question, len(whom))
	for i, who := range whom {
		questions[i] = partiesOf(w.who)
		questions[i].Action, questions[i].Resource, questions[i].Probe = message.ActionSend, w.who.GRN, true
		if g, err := grn.Parse(who); err == nil && g.ServiceType == registration.ServiceType {
			questions[i].Resource = g
		}
	}
	decisions, err := s.decisions.Evaluations(r.Context(), questions)
	if err != nil {
		return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	for i, who := range whom {
		if !decisions[i].Allowed {
			out[who] = errMentionRefused
		}
	}
	return out, nil
}

// askReaders puts into readers whether each of whom may read the page:
// a person by themselves, and a registered bot where both it and its
// owner may, as its notices are listed. Whoever is neither may not.
func (s *Server) askReaders(r *http.Request, w commenter, whom []string, readers map[string]bool) error {
	var asked []string
	var questions []policydecision.Question
	for _, who := range whom {
		readers[who] = false
		q, ok, err := s.readerQuestion(r.Context(), who)
		if err != nil {
			return err
		}
		if ok {
			q.Action, q.Resource, q.Probe = org.ActionDocumentRead, docOf(w.on.Org, w.on.Node), true
			asked, questions = append(asked, who), append(questions, q)
		}
	}
	if len(questions) == 0 {
		return nil
	}
	decisions, err := s.decisions.Evaluations(r.Context(), questions)
	if err != nil {
		return errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	for i, who := range asked {
		readers[who] = decisions[i].Allowed
	}
	return nil
}

func (s *Server) readerQuestion(ctx context.Context, who string) (policydecision.Question, bool, error) {
	g, err := grn.Parse(who)
	if err != nil {
		return policydecision.Question{}, false, nil
	}
	switch {
	case g.ServiceType == user.ServiceType:
		return policydecision.Question{Subject: g}, true, nil
	case g.ServiceType != registration.ServiceType || s.registrations == nil:
		return policydecision.Question{}, false, nil
	}
	held, err := s.registrations.Get(ctx, g)
	if errorx.IsKind(err, errorx.KindNotFound) {
		// A bot the organization runs itself has no owner to ask with.
		return policydecision.Question{Subject: g}, true, nil
	}
	if err != nil {
		return policydecision.Question{}, false, err
	}
	return policydecision.Question{Subject: held.Owner, Actor: g}, held.State == registration.StateActive, nil
}

func commentQuery(thread *string, resolved *bool, size *int32, token *string) (document.CommentQuery, error) {
	p, err := listfilter.ParsePage(size, token, document.ThreadsPerPage)
	q := document.CommentQuery{Page: p, Resolved: resolved != nil && *resolved}
	if thread != nil {
		q.Thread = *thread
	}
	return q, err
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request, who commenter, q document.CommentQuery) {
	out, err := s.cowork.Comments(r.Context(), who.on, q)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.markComments(r, who, out); err != nil {
		writeError(w, err)
		return
	}
	if err := s.commentsGiven(r, who, &out); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, commentListToAPI(out))
}

// markComments marks the run of a task's errand where a comment of l
// has outside words, or the page's words it is on do.
func (s *Server) markComments(r *http.Request, who commenter, l document.CommentList) error {
	if who.who.Errand == nil || who.who.Errand.Task == "" {
		return nil
	}
	marked := slices.ContainsFunc(l.Comments, func(c document.Comment) bool { return c.Outside }) ||
		slices.ContainsFunc(l.Threads, func(t document.Thread) bool { return t.First.Outside })
	if !marked && who.on.Node != "" && slices.ContainsFunc(l.Threads, func(t document.Thread) bool { return t.Place != nil }) {
		n, err := s.cowork.Node(r.Context(), who.on.Org, who.on.Node)
		if err != nil {
			return err
		}
		marked = n.Outside
	}
	return s.markLoaded(r, who.who, marked)
}

// commentsGiven leaves out of l the comments a run of a bot is not given,
// and the conversations on words of a page it is not ([asGiven]).
func (s *Server) commentsGiven(r *http.Request, who commenter, l *document.CommentList) error {
	if forRun(r) == nil {
		return nil
	}
	marked := map[string]bool{}
	page := true
	if who.on.Node != "" {
		n, err := s.cowork.Node(r.Context(), who.on.Org, who.on.Node)
		if err != nil {
			return err
		}
		page = n.Outside
	}
	ids := []string{}
	add := func(id string, outside bool) {
		if _, there := marked[id]; !there {
			ids = append(ids, id)
		}
		marked[id] = marked[id] || outside
	}
	for _, c := range l.Comments {
		add(c.ID, c.Outside)
	}
	for _, t := range l.Threads {
		add(t.First.ID, t.First.Outside || t.Place != nil && page)
	}
	kept, err := asGiven(s, r, ids, func(id string) bool { return marked[id] })
	if err != nil {
		return err
	}
	l.Comments = slices.DeleteFunc(l.Comments, func(c document.Comment) bool { return !slices.Contains(kept, c.ID) })
	l.Threads = slices.DeleteFunc(l.Threads, func(t document.Thread) bool { return !slices.Contains(kept, t.First.ID) })
	return nil
}

// comment asks to read too where the comment is on some words: whether
// the page holds them is told by the answer.
func (s *Server) comment(w http.ResponseWriter, r *http.Request, who commenter) {
	var body apigen.CoworkCommentDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Place != nil {
		if err := s.mayReadComments(r, who); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.counts(r, who); err != nil {
		writeError(w, err)
		return
	}
	draft := commentDraftFromAPI(body)
	// An empty comment is refused, so a line does not make one of it. A
	// person on a copy writes in no run.
	if who.c != nil && strings.TrimSpace(draft.Body) != "" {
		words, err := s.namedText(r, who.c.org, &draft.Body)
		if err != nil {
			writeError(w, err)
			return
		}
		draft.Body = *words
	}
	out, err := s.tells(r, who, draft.Body, func(t document.CommentTelling) (out document.Comment, err error) {
		if who.who.Errand == nil {
			return s.cowork.Comment(r.Context(), who.on, who.id(), draft, t)
		}
		err = s.writes(r, who.c, who.on.Node, func(to document.NodeStore, bot string) error {
			out, err = to.Comment(r.Context(), who.on, bot, draft, t)
			return err
		})
		return out, err
	})
	if err != nil {
		writeError(w, err)
		return
	}
	saysOwn(r)
	writeJSON(w, http.StatusCreated, commentToAPI(out))
}

// changeComment asks to read too, before it writes: whoever resolves a
// conversation is answered its first comment, which another may have
// written, and whoever changes their own is answered who resolved it.
func (s *Server) changeComment(w http.ResponseWriter, r *http.Request, who commenter, id string) {
	if err := s.mayReadComments(r, who); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkCommentChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.counts(r, who); err != nil {
		writeError(w, err)
		return
	}
	if who.c != nil && body.Body != nil && strings.TrimSpace(*body.Body) != "" {
		named, err := s.namedText(r, who.c.org, body.Body)
		if err != nil {
			writeError(w, err)
			return
		}
		body.Body = named
	}
	change, words := document.CommentChange{Body: body.Body, Resolved: body.Resolved}, ""
	if body.Body != nil {
		words = *body.Body
	}
	out, err := s.tells(r, who, words, func(t document.CommentTelling) (document.Comment, error) {
		return s.cowork.ChangeComment(r.Context(), who.on, who.id(), id, change, t)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	told, err := s.tellsOf(r, who.who, out.Outside)
	if err != nil {
		writeError(w, err)
		return
	}
	if !told {
		out = document.Comment{ID: out.ID, Thread: out.Thread, Body: words, At: out.At, EditedAt: out.EditedAt, Outside: out.Outside}
	}
	writeJSON(w, http.StatusOK, commentToAPI(out))
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request, who commenter, id string) {
	manages, err := s.managesComments(r, who)
	if err == nil {
		err = s.counts(r, who)
	}
	if err == nil {
		err = s.cowork.DeleteComment(r.Context(), who.on, who.id(), id, manages)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func commentDraftFromAPI(in apigen.CoworkCommentDraft) document.CommentDraft {
	out := document.CommentDraft{Body: in.Body}
	if in.Thread != nil {
		out.Thread = *in.Thread
	}
	if p := in.Place; p != nil {
		out.Place = &document.PlaceDraft{At: p.At, Quote: cowork.Quote{Text: p.Quote}}
		if p.Before != nil {
			out.Place.Quote.Before = *p.Before
		}
		if p.After != nil {
			out.Place.Quote.After = *p.After
		}
		if p.Block != nil {
			out.Place.Block = *p.Block
		}
		if p.Version != nil {
			out.Place.Version = *p.Version
		}
	}
	return out
}

func commentToAPI(c document.Comment) apigen.CoworkComment {
	out := apigen.CoworkComment{
		Id: c.ID, Thread: optional(c.Thread), Author: c.Author, Name: c.Name, Bot: c.Bot, Body: c.Body, At: c.At, EditedAt: c.EditedAt,
		Outside: &c.Outside,
	}
	if c.On != nil {
		owner := coworkPerson(c.On.Owner, c.On.OwnerName)
		out.For, out.Look = &owner, lookToAPI(c.On.BotLook)
	}
	if c.Deleted {
		out.Deleted = &c.Deleted
	}
	if c.Resolved != nil {
		out.Resolved = &apigen.CoworkResolution{By: coworkPerson(c.Resolved.By, c.Resolved.Name), At: c.Resolved.At}
	}
	if len(c.Unreached) > 0 {
		out.Unreached = &c.Unreached
	}
	return out
}

func commentsToAPI(in []document.Comment) []apigen.CoworkComment {
	out := make([]apigen.CoworkComment, 0, len(in))
	for _, c := range in {
		out = append(out, commentToAPI(c))
	}
	return out
}

func commentsStateToAPI(s document.CommentsState) *apigen.CoworkCommentsState {
	return &apigen.CoworkCommentsState{Open: s.Open, Revision: s.Revision}
}

// commentListToAPI answers threads as a list always: a client that finds
// none takes the server for one that has no conversations.
func commentListToAPI(l document.CommentList) apigen.CoworkCommentList {
	threads := make([]apigen.CoworkThread, 0, len(l.Threads))
	for _, t := range l.Threads {
		out := apigen.CoworkThread{Id: t.First.ID, First: commentToAPI(t.First), Count: t.Count, LastAt: t.LastAt}
		if p := t.Place; p != nil {
			out.Place = &apigen.CoworkPlace{Quote: p.Quote}
			if p.Span != nil {
				out.Place.Start, out.Place.End, out.Place.Block = &p.Span.Start, &p.Span.End, optional(p.Block)
			}
		}
		threads = append(threads, out)
	}
	return apigen.CoworkCommentList{
		Comments: commentsToAPI(l.Comments), Threads: &threads, Version: &l.Version, Revision: &l.Revision, NextPageToken: l.Next,
	}
}

// ListCoworkComments answers the conversations on a page.
func (s *Server) ListCoworkComments(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.ListCoworkCommentsParams) {
	who, err := s.onPage(r, orgSlug, id, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := commentQuery(params.Thread, params.Resolved, params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listComments(w, r, who, q)
}

// CommentCoworkNode comments on a page.
func (s *Server) CommentCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	who, err := s.onPage(r, orgSlug, id, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.comment(w, r, who)
}

// ChangeCoworkComment changes a comment on a page, or resolves or
// reopens its conversation.
func (s *Server) ChangeCoworkComment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, comment apigen.CoworkCommentID) {
	who, err := s.onPage(r, orgSlug, id, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.changeComment(w, r, who, comment)
}

// DeleteCoworkComment deletes a comment on a page.
func (s *Server) DeleteCoworkComment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, comment apigen.CoworkCommentID) {
	who, err := s.onPage(r, orgSlug, id, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.deleteComment(w, r, who, comment)
}

// ListCoworkCopyComments answers the conversations on a shared personal
// page as its owner.
func (s *Server) ListCoworkCopyComments(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource, params apigen.ListCoworkCopyCommentsParams) {
	who, err := s.onCopy(r, source)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := commentQuery(params.Thread, params.Resolved, params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listComments(w, r, who, q)
}

// CommentCoworkCopy comments on a shared personal page as its owner.
func (s *Server) CommentCoworkCopy(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource) {
	who, err := s.onCopy(r, source)
	if err != nil {
		writeError(w, err)
		return
	}
	s.comment(w, r, who)
}

// ChangeCoworkCopyComment changes a comment on a shared personal page
// as its owner, or resolves or reopens its conversation.
func (s *Server) ChangeCoworkCopyComment(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource, comment apigen.CoworkCommentID) {
	who, err := s.onCopy(r, source)
	if err != nil {
		writeError(w, err)
		return
	}
	s.changeComment(w, r, who, comment)
}

// DeleteCoworkCopyComment deletes a comment on a shared personal page
// as its owner.
func (s *Server) DeleteCoworkCopyComment(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource, comment apigen.CoworkCommentID) {
	who, err := s.onCopy(r, source)
	if err != nil {
		writeError(w, err)
		return
	}
	s.deleteComment(w, r, who, comment)
}

// ListCoworkSharedPageComments answers the conversations on a page
// shared with the caller.
func (s *Server) ListCoworkSharedPageComments(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID, params apigen.ListCoworkSharedPageCommentsParams) {
	who, err := s.onMyShare(r, share, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := commentQuery(params.Thread, params.Resolved, params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listComments(w, r, who, q)
}

// CommentCoworkSharedPage comments on a page shared with the caller.
func (s *Server) CommentCoworkSharedPage(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID) {
	who, err := s.onMyShare(r, share, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.comment(w, r, who)
}

// ChangeCoworkSharedPageComment changes a comment on a page shared with
// the caller, or resolves or reopens its conversation.
func (s *Server) ChangeCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID, comment apigen.CoworkCommentID) {
	who, err := s.onMyShare(r, share, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.changeComment(w, r, who, comment)
}

// DeleteCoworkSharedPageComment deletes a comment on a page shared with
// the caller.
func (s *Server) DeleteCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID, comment apigen.CoworkCommentID) {
	who, err := s.onMyShare(r, share, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.deleteComment(w, r, who, comment)
}

// ListBotCoworkSharedPageComments answers the conversations on a page
// shared with the bot.
func (s *Server) ListBotCoworkSharedPageComments(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share apigen.CoworkShareID, params apigen.ListBotCoworkSharedPageCommentsParams) {
	who, err := s.onBotShare(r, orgSlug, bot, share, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := commentQuery(params.Thread, params.Resolved, params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listComments(w, r, who, q)
}

// CommentBotCoworkSharedPage comments on a page shared with the bot.
func (s *Server) CommentBotCoworkSharedPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share apigen.CoworkShareID) {
	who, err := s.onBotShare(r, orgSlug, bot, share, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.comment(w, r, who)
}

// ChangeBotCoworkSharedPageComment changes a comment on a page shared
// with the bot, or resolves or reopens its conversation.
func (s *Server) ChangeBotCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share apigen.CoworkShareID, comment apigen.CoworkCommentID) {
	who, err := s.onBotShare(r, orgSlug, bot, share, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.changeComment(w, r, who, comment)
}

// DeleteBotCoworkSharedPageComment deletes a comment on a page shared
// with the bot.
func (s *Server) DeleteBotCoworkSharedPageComment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share apigen.CoworkShareID, comment apigen.CoworkCommentID) {
	who, err := s.onBotShare(r, orgSlug, bot, share, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.deleteComment(w, r, who, comment)
}
