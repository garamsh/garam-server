package api

import (
	"log/slog"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What an errand's bot asks its owner and what the owner answers
// (ADR-0395 decisions 14 and 15). The bot asks with its run's token and
// the owner answers in their own session: no token of a bot's reaches
// the answer.

// AskMyOwner has a run ask the bot's owner something.
func (s *Server) AskMyOwner(w http.ResponseWriter, r *http.Request, _ apigen.ErrandId) {
	var body apigen.ErrandAskDraft
	s.askOwner(w, r, &body, func() document.ErrandQuestion {
		q := document.ErrandQuestion{Kind: document.ErrandAsk(body.Kind)}
		switch q.Kind {
		case document.ErrandAsksQuestion:
			q.Asks = *questionFromAPI(&apigen.CoworkQuestionDraft{Text: chatQuery(body.Text), Buttons: body.Buttons})
			q.Context = chatQuery(body.Context)
		case document.ErrandAsksRead:
			q.Asks.Text, q.Pages = chatQuery(body.Text), []document.ErrandPage{{Page: chatQuery(body.Page)}}
		case document.ErrandAsksCopy:
			q.Skill = chatQuery(body.Skill)
			if body.Length != nil {
				q.Length = *body.Length
			}
		default:
			// Garam's own kind and one it does not know are asked by no
			// bot.
			q.Kind = ""
		}
		return q
	})
}

// HandBackToMyOwner has a run hand back what it could not do.
func (s *Server) HandBackToMyOwner(w http.ResponseWriter, r *http.Request, _ apigen.ErrandId) {
	var body apigen.ErrandHandBack
	s.askOwner(w, r, &body, func() document.ErrandQuestion {
		return document.ErrandQuestion{Kind: document.ErrandHandedBack, HandedBack: &document.ErrandHandBack{Done: body.Done, Left: body.Left, Why: body.Why}}
	})
}

// askOwner asks the owner what question makes of body. Whoever reads
// the task reads it, so it is held to what the run has read as a write
// is. That a page is not there, or not its owner's to read, is told to
// the owner alone.
func (s *Server) askOwner(w http.ResponseWriter, r *http.Request, body any, question func() document.ErrandQuestion) {
	c, err := s.runCaller(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := decodeJSON(r, body); err != nil {
		writeError(w, err)
		return
	}
	q := question()
	if err := q.Check(); err != nil {
		writeError(w, err)
		return
	}
	if c.user.Errand.Task != "" {
		s.askTaskOwner(w, r, c, q)
		return
	}
	page := c.user.Errand.Page
	if err := s.mayOn(r, c, page, org.ActionDocumentWrite); err != nil {
		writeError(w, err)
		return
	}
	if err := s.admitErrand(r.Context(), c); err != nil {
		writeError(w, err)
		return
	}
	reads := false
	if q.Kind == document.ErrandAsksRead {
		if about, err := documentGRN(c.org, q.Pages[0].Page); err == nil {
			if reads, err = s.reads(r.Context(), c.user.GRN, about); err != nil {
				writeError(w, err)
				return
			}
		}
	}
	err = s.writes(r, c, page, func(to document.NodeStore, _ string) error {
		if !reads {
			return to.AskOwner(r.Context(), c.org, q, nil)
		}
		// An error here would tell the bot that the page is one its
		// owner reads. The owner is asked, and shown that who else would
		// read it is not known.
		asked, err := s.readersCovered(r, c.org, page, []string{q.Pages[0].Page})
		if err != nil {
			slog.WarnContext(r.Context(), "who would read a page an errand asks for is not known",
				slog.String("errand", c.user.Errand.ID), slog.String("error", err.Error()))
			asked = document.ErrandAsked{}
		}
		return to.AskOwner(r.Context(), c.org, q, &asked)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// runCaller is who a route of a run's own word acts for: the bot's
// owner, under the errand its token names.
func (s *Server) runCaller(r *http.Request) (*caller, error) {
	if !delegatedPresented(r) {
		return nil, errorx.New(errorx.KindUnauthenticated, "a run speaks with its own token")
	}
	u, err := s.delegated(r)
	if err != nil {
		return nil, err
	}
	if u.Errand == nil {
		return nil, identity.ErrInsufficientScope
	}
	return s.callerIn(r, u.Errand.Org, u)
}

// AnswerErrandQuestion keeps the caller's answer to what their bot
// asked.
func (s *Server) AnswerErrandQuestion(w http.ResponseWriter, r *http.Request, id apigen.ErrandId, question apigen.QuestionId) {
	current, page, ofTask, err := s.myErrand(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if ofTask != nil {
		s.answerTaskErrand(w, r, *ofTask, string(question), current.session.ID)
		return
	}
	e := *page
	var body apigen.ErrandAnswerDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if e.State == cowork.ErrandOver {
		writeError(w, document.ErrErrandOver)
		return
	}
	c, err := s.errandOwner(r, e.Org.Identifier, e.Page)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayGiveErrand(r, c, e.Page); err != nil {
		writeError(w, err)
		return
	}
	asked, err := s.cowork.ErrandQuestion(r.Context(), e, question)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := errandAnswerOf(body)
	if err == nil && asked.Answer == nil {
		err = asked.Takes(a)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if a.Press == document.ErrandLet {
		if err := s.mayLet(r, c, asked); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.cowork.AnswerOwner(r.Context(), e, asked.ID, current.session.ID, a); err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, e.Page)
}

// mayLet refuses to let a bot have the pages of q where the caller may
// not read each, which is answered as one that is not there, or where a
// policy forbids them errands on a page the bot asks to read.
func (s *Server) mayLet(r *http.Request, c *caller, q document.ErrandQuestion) error {
	for _, p := range q.Pages {
		if _, err := documentGRN(c.org, p.Page); err != nil {
			return document.ErrUnknownNode
		}
	}
	reads, err := visible(s, r, c, org.ActionDocumentRead, q.Pages, func(p document.ErrandPage) grn.GRN { return docOf(c.org, p.Page) })
	switch {
	case err != nil:
		return err
	case len(reads) < len(q.Pages):
		return document.ErrUnknownNode
	case q.Kind != document.ErrandAsksRead:
		return nil
	}
	return s.mayErrand(r, c, q.Pages[0].Page)
}

// errandAnswerOf reads an answer, which is exactly one of its three.
func errandAnswerOf(d apigen.ErrandAnswerDraft) (document.ErrandAnswer, error) {
	given := 0
	for _, there := range []bool{d.Press != nil, d.Button != nil, d.Words != nil} {
		if there {
			given++
		}
	}
	if given != 1 {
		return document.ErrandAnswer{}, document.ErrErrandAnswer
	}
	a := document.ErrandAnswer{Button: d.Button, Words: chatQuery(d.Words)}
	if d.Press != nil {
		if a.Press = document.ErrandPress(*d.Press); a.Press == "" {
			return a, document.ErrErrandAnswer
		}
	}
	return a, nil
}

// ownsErrand reports whether the reader is the errand's owner in
// person. A run speaks for its owner and is told no more than whoever
// else reads the task.
func (v taskViewer) ownsErrand(e document.Errand) bool { return v.inPerson && v.who == e.Owner }

// errandQuestion is what the errand's owner was asked last, as the
// reader may know it: the pages, their readers and what is copied are
// the owner's alone.
func (v taskViewer) errandQuestion(e document.Errand) *apigen.CoworkErrandQuestion {
	q := e.Question
	if q == nil {
		return nil
	}
	owns := v.ownsErrand(e)
	out := &apigen.CoworkErrandQuestion{
		Id: q.ID, Kind: apigen.CoworkErrandQuestionKind(q.Kind), Text: optional(q.Asks.Text), By: errandBot(e.Bot, e.BotName, e.BotLook), At: q.At,
		Yours: owns && q.Answer == nil && e.State == cowork.ErrandAsking && v.errands[e.Page] == apigen.CoworkMayErrandYes,
	}
	if q.Kind == document.ErrandAsksQuestion {
		buttons := buttonsToAPI(q.Asks.Buttons)
		out.Buttons = &buttons
	}
	if b := q.HandedBack; b != nil {
		out.HandedBack = &apigen.ErrandHandBack{Done: b.Done, Left: b.Left, Why: b.Why}
	}
	if a := q.Answer; a != nil {
		out.Answer = &apigen.CoworkErrandAnswer{By: v.person(e.Owner), At: a.At, Button: a.Button, Words: optional(a.Words)}
		if a.Press != "" {
			press := apigen.CoworkErrandPress(a.Press)
			out.Answer.Press = &press
		}
		if a.Button != nil && *a.Button < len(q.Asks.Buttons) {
			out.Answer.Label = &q.Asks.Buttons[*a.Button].Label
		}
	}
	if !owns {
		return out
	}
	out.Skill = optional(q.Skill)
	if q.Length > 0 {
		out.Length = &q.Length
	}
	if out.Yours {
		presses := v.presses(e)
		out.Presses = &presses
	}
	if len(q.Pages) > 0 {
		pages := make([]apigen.CoworkErrandPage, 0, len(q.Pages))
		for _, p := range q.Pages {
			title, reads := v.titles[docOf(e.Org, p.Page)]
			page := apigen.CoworkErrandPage{Id: p.Page, Title: title}
			if !reads {
				page.Unreadable = new(true)
			}
			pages = append(pages, page)
		}
		out.Pages = &pages
	}
	if len(q.Pages) > 0 && !q.Many {
		readers := []apigen.CoworkErrandReader{}
		for _, who := range readersOf(*q) {
			readers = append(readers, v.errandReader(who))
		}
		out.Readers = &readers
	}
	return out
}

// presses are the buttons of garam's own that the owner of e may answer
// its question with now.
func (v taskViewer) presses(e document.Errand) []apigen.CoworkErrandPress {
	out := []apigen.CoworkErrandPress{}
	q := *e.Question
	lets := q.Takes(document.ErrandAnswer{Press: document.ErrandLet}) == nil
	for _, p := range q.Pages {
		page := docOf(e.Org, p.Page)
		_, reads := v.titles[page]
		lets = lets && reads && (q.Kind != document.ErrandAsksRead || !v.shut[page])
	}
	if lets {
		out = append(out, apigen.CoworkErrandLet)
	}
	if q.Takes(document.ErrandAnswer{Press: document.ErrandStartOver}) == nil {
		out = append(out, apigen.CoworkErrandStartOver)
	}
	return out
}

// readersOf are who would come to read the pages of q, each once.
func readersOf(q document.ErrandQuestion) []string {
	var out []string
	for _, p := range q.Pages {
		out = append(out, p.Readers...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (v taskViewer) errandReader(who string) apigen.CoworkErrandReader {
	switch who {
	case document.ReadersOrg:
		return apigen.CoworkErrandReader{Kind: apigen.CoworkErrandReaderOrganization}
	case document.ReadersLink:
		return apigen.CoworkErrandReader{Kind: apigen.CoworkErrandReaderLink}
	}
	name, kind := v.names[who], apigen.CoworkErrandReaderPerson
	if g, err := grn.Parse(who); err == nil && g.ServiceType == org.ServiceTypeGroup {
		kind = apigen.CoworkErrandReaderTeam
	}
	return apigen.CoworkErrandReader{Kind: kind, Id: &who, Name: &name}
}

// errandTitles answers the titles of the pages the errands' owner who
// is asked about, but for one they may not read any more, and which of
// those the bot asks to read a policy forbids them errands on.
func (s *Server) errandTitles(r *http.Request, who *user.User, tasks []document.TaskPage) (map[grn.GRN]string, map[grn.GRN]bool, error) {
	type about struct {
		org  grn.GRN
		page string
		read bool
	}
	pageOf := func(a about) grn.GRN { return docOf(a.org, a.page) }
	var asked []about
	for _, p := range tasks {
		if p.Errand == nil || p.Errand.Question == nil || !who.InPerson() || p.Errand.Owner != who.GRN.String() {
			continue
		}
		for _, q := range p.Errand.Question.Pages {
			if _, err := documentGRN(p.Org, q.Page); err == nil {
				asked = append(asked, about{p.Org, q.Page, p.Errand.Question.Kind == document.ErrandAsksRead})
			}
		}
	}
	out := map[grn.GRN]string{}
	if len(asked) == 0 {
		return out, nil, nil
	}
	reads, err := visible(s, r, &caller{user: who}, org.ActionDocumentRead, asked, pageOf)
	if err != nil {
		return nil, nil, err
	}
	byOrg, shut := map[grn.GRN][]string{}, map[grn.GRN]bool{}
	var opens []about
	for _, a := range reads {
		byOrg[a.org] = append(byOrg[a.org], a.page)
		if a.read {
			opens, shut[pageOf(a)] = append(opens, a), true
		}
	}
	may, err := visible(s, r, &caller{user: who}, org.ActionDocumentErrand, opens, pageOf)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range may {
		delete(shut, pageOf(a))
	}
	for o, ids := range byOrg {
		titles, err := s.cowork.PageTitles(r.Context(), o, ids)
		if err != nil {
			return nil, nil, err
		}
		for id, title := range titles {
			out[docOf(o, id)] = title
		}
	}
	return out, shut, nil
}

// mayErrands answers of each of tasks, by its page, whether who may
// have a bot of theirs do it, and why not. Whoever is not the assignee
// is told that before any other reason. offs are the organizations that
// turned errands off, and writes the pages who may write.
func (s *Server) mayErrands(r *http.Request, who *user.User, tasks []document.TaskPage, offs map[grn.GRN]bool, writes map[string]bool) (map[string]apigen.CoworkMayErrand, error) {
	out := make(map[string]apigen.CoworkMayErrand, len(tasks))
	var ask []document.TaskPage
	for _, p := range tasks {
		switch {
		case !who.InPerson() || p.Task.Assignee != who.GRN.String():
			out[p.Node.ID] = apigen.CoworkMayErrandNotAssignee
		case offs[p.Org]:
			out[p.Node.ID] = apigen.CoworkMayErrandOff
		default:
			out[p.Node.ID] = apigen.CoworkMayErrandForbidden
			if writes[p.Node.ID] {
				ask = append(ask, p)
			}
		}
	}
	may, err := visible(s, r, &caller{user: who}, org.ActionDocumentErrand, ask, func(p document.TaskPage) grn.GRN { return docOf(p.Org, p.Node.ID) })
	if err != nil {
		return nil, err
	}
	for _, p := range may {
		out[p.Node.ID] = apigen.CoworkMayErrandYes
	}
	return out, nil
}
