package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The Inbox of the base's tasks (garam ADR-0475 decisions 9 to 11;
// ADR-0467 decision 12). A row is a reference: what it says is read from
// its task as the list is, by the reader's own right.

const (
	// inboxSize is the most links, or with `link` rows, a page holds.
	inboxSize = 100
	// inboxPerLink is how many rows of one link a list answers.
	inboxPerLink = 20
	// inboxMarkMost is the most rows one request marks.
	inboxMarkMost = 100
	// inboxLineRunes is the most a row's line holds.
	inboxLineRunes = 200
	// inboxLaterMost is the furthest a row is put off.
	inboxLaterMost = 366 * 24 * time.Hour
)

var (
	errInboxIDs   = errorx.New(errorx.KindInvalidArgument, "ids are 1 to 100 rows")
	errInboxNone  = errorx.New(errorx.KindInvalidArgument, "give at least one of read, done and later")
	errInboxLater = errorx.New(errorx.KindInvalidArgument, "later is a time in RFC 3339, at most a year away, or empty")
)

// inboxAsk is what a list of an Inbox asks for.
type inboxAsk struct {
	done, unread bool
	// started keeps to a bot's rows that started a run, or to those that
	// started none and still may.
	started *bool
	// link is the one thing whose rows are listed, without a locator,
	// and empty for every link.
	link string
	size int
	// ofBot is a list of a bot's own Inbox, whose rows of calls say that
	// it was answered.
	ofBot bool
}

func inboxAskOf(done, unread *bool, link *apigen.ResourceLink, size *apigen.PageSize) (inboxAsk, error) {
	p, err := listfilter.ParsePage(size, nil, inboxSize)
	if err != nil {
		return inboxAsk{}, err
	}
	out := inboxAsk{done: done != nil && *done, unread: unread != nil && *unread, size: p.Size}
	if raw := chatQuery(link); raw != "" {
		out.link, _, _ = strings.Cut(raw, "#")
		// An https address is a link too, one no row has yet, and so is the
		// name of a company's file, whose type no manifest declares.
		_, err := grn.Parse(out.link)
		if err != nil && !errors.Is(err, grn.ErrUndeclared) && !strings.HasPrefix(out.link, "https://") &&
			!directmessage.IsLink(out.link) {
			return inboxAsk{}, errorx.New(errorx.KindInvalidArgument, "link is a GRN, with a locator or without")
		}
	}
	return out, nil
}

// unstarted reports whether a asks for the rows that started no run.
func (a inboxAsk) unstarted() bool { return a.started != nil && !*a.started }

// listing is what a asks of the organization of, after the place given.
func (a inboxAsk) listing(who string, of grn.GRN, after *task.Place) task.InboxListing {
	l := task.InboxListing{
		Who: who, Done: a.done, Unread: a.unread, Started: a.started, After: after, Max: a.size + 1, PerTask: inboxPerLink + 1,
	}
	if a.link == "" {
		return l
	}
	// A link is a task's, what a service told of or a company's file, and
	// has rows of that alone.
	l.Task, l.Link = "none", a.link
	if g, err := grn.Parse(a.link); err == nil && g == grn.New(of.Identifier, "task", g.Identifier) {
		l.Task = g.Identifier
	}
	return l
}

// inboxEntry is what a page counts in one organization: a link and its
// rows, or with `link` one row.
type inboxEntry struct {
	place task.Place
	link  string
	rows  []inboxDrawn
	more  bool
}

// inboxDrawn is a row as it is answered, and whether outside words are in
// what it says.
type inboxDrawn struct {
	apigen.InboxRow
	outside, unstarted bool
	// untold is a row garam cannot say of whether outside words are in it.
	untold bool
}

type inboxPart struct {
	entries       []inboxEntry
	yours, unread int
}

// inboxIn reads c's Inbox of one organization. Where the policy service
// lets them read no task, their rows are answered as hidden ones.
func (s *Server) inboxIn(r *http.Request, c *caller, orgName string, a inboxAsk, after *task.Place) (inboxPart, error) {
	var part inboxPart
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	mayRead, err := s.allows(probe, c, c.org, org.ActionTaskRead)
	if err != nil {
		return part, err
	}
	who := c.user.GRN.String()
	page, err := s.tasks.Inbox(r.Context(), c.org, a.listing(who, c.org, after))
	if err != nil {
		return part, err
	}
	part.unread = page.Unread
	if mayRead {
		part.yours = page.Waiting
	}
	var calls []botCalls
	// A person's rows of calls start nothing. A bot's may.
	if !a.unstarted() || a.ofBot {
		if calls, err = s.listedCalls(r, c, a, after); err != nil {
			return part, err
		}
	}
	yourCalls, err := s.yourCalls(r, c)
	if err != nil {
		return part, err
	}
	part.yours += yourCalls
	// The reader and each bot still there are of the organization.
	members := append(page.Members, who)
	var ids []string
	for _, g := range calls {
		ids = append(ids, g.bot.String(), who)
		if g.rows[0].BotThere {
			members = append(members, g.bot.String())
		}
	}
	for i := range page.Groups {
		g := &page.Groups[i]
		if !mayRead {
			g.Task = nil
		}
		for _, row := range g.Rows {
			if row.Company != nil {
				ids = append(ids, row.Company.By)
			}
			if g.Task == nil {
				continue
			}
			if row.Move != nil {
				ids = append(ids, row.Move.By, row.Move.For)
				if q := g.Task.Sent(*row.Move); q != nil && q.Answer != nil {
					ids = append(ids, q.Answer.By)
				}
			}
			if row.Comment != nil {
				ids = append(ids, row.Comment.By, row.Comment.For)
			}
		}
	}
	words, err := s.readEvents(r, c, page.Groups, grn.GRN{})
	if err != nil {
		return part, err
	}
	said := words.ids()
	if len(said) > 0 {
		of, err := s.tasks.ActiveOf(r.Context(), c.org, said)
		if err != nil {
			return part, err
		}
		members = append(members, of...)
	}
	v, err := s.taskViewing(r, c, append(ids, said...))
	if err != nil {
		return part, err
	}
	view := inboxViewing{taskViewing: v, org: c.org.Identifier, orgName: orgName, members: members}
	if view.direct, view.answers, err = s.receivedIn(r, c, page.Groups); err != nil {
		return part, err
	}
	part.entries = view.entries(a, page.Groups, words)
	if len(calls) == 0 {
		return part, nil
	}
	var asked []*apigen.ConnectionCall
	for _, g := range calls {
		e, err := view.calls(g)
		if err != nil {
			return part, err
		}
		for _, row := range e.rows {
			if row.Ask != nil {
				asked = append(asked, row.Ask.Call)
			}
		}
		part.entries = append(part.entries, e)
	}
	if err := s.nameSlackChannels(r.Context(), c.org, c.user.GRN, asked...); err != nil {
		return part, err
	}
	// A call's row says what its run had read, to who reads the call.
	fields := map[string][]**[]apigen.ContentSource{}
	for _, e := range part.entries {
		for i := range e.rows {
			if row := &e.rows[i]; row.Of.Type == apigen.InboxOfCall && row.Preview == apigen.LinkPreviewRead {
				fields[row.Of.Id] = append(fields[row.Of.Id], &row.ContentFrom)
			}
		}
	}
	if err := s.fillContentFrom(r.Context(), c.org, fields); err != nil {
		return part, err
	}
	slices.SortFunc(part.entries, func(a, b inboxEntry) int { return a.place.Compare(b.place) })
	return part, nil
}

// outsideInboxIn reads who's rows of no organization, which only a
// service's events have.
// viewer is the person who reads it where that is not who: a bot's owner.
func (s *Server) outsideInboxIn(r *http.Request, who *user.User, viewer grn.GRN, a inboxAsk, after *task.Place) (inboxPart, error) {
	var part inboxPart
	c := &caller{user: who}
	page, err := s.tasks.Inbox(r.Context(), grn.GRN{}, a.listing(who.GRN.String(), grn.GRN{}, after))
	if err != nil {
		return part, err
	}
	part.unread = page.Unread
	words, err := s.readEvents(r, c, page.Groups, viewer)
	if err != nil {
		return part, err
	}
	v, err := s.taskViewing(r, c, words.ids())
	if err != nil {
		return part, err
	}
	view := inboxViewing{taskViewing: v}
	part.entries = view.entries(a, page.Groups, words)
	return part, nil
}

// entries are what a page counts of groups: a link and its rows, or with
// `link` one row.
func (v inboxViewing) entries(a inboxAsk, groups []task.InboxGroup, words eventWords) []inboxEntry {
	var out []inboxEntry
	for _, g := range groups {
		link, draw := g.Link, func(row task.InboxRow) inboxDrawn {
			switch {
			case row.Company != nil:
				return inboxDrawn{InboxRow: v.company(g, row)}
			case row.OfType == task.OfDirect:
				return v.received(g, row)
			}
			return v.event(g, row, words)
		}
		if g.TaskID != "" {
			link = grn.New(v.org, "task", g.TaskID).String()
			draw = func(row task.InboxRow) inboxDrawn { return v.drawn(g, link, row) }
		}
		if a.link != "" {
			for _, row := range g.Rows {
				out = append(out, inboxEntry{
					place: task.Place{At: row.At, ID: row.ID}, link: link, rows: []inboxDrawn{draw(row)},
				})
			}
			continue
		}
		e := inboxEntry{place: task.Place{At: g.At, ID: g.Key()}, link: link, more: len(g.Rows) > inboxPerLink}
		for _, row := range g.Rows[:min(len(g.Rows), inboxPerLink)] {
			e.rows = append(e.rows, draw(row))
		}
		out = append(out, e)
	}
	return out
}

// inboxViewing turns rows into what the API answers one reader.
type inboxViewing struct {
	taskViewing
	org, orgName string
	members      []string
	// direct are the messages rows are of, by their id, and answers
	// whether the reader may send one now.
	direct  map[string]directmessage.Received
	answers bool
}

func (v inboxViewing) sender(id string) *apigen.InboxSender {
	if id == "" {
		return nil
	}
	p := v.person(id)
	standing := apigen.InboxSenderOutOfOrg
	switch {
	case v.org == "":
		// Of no organization there is none to stand to.
		standing = apigen.InboxSenderUnknown
	case slices.Contains(v.members, id):
		standing = apigen.InboxSenderInOrg
	}
	return &apigen.InboxSender{Id: p.Id, Name: p.Name, Bot: p.Bot, Standing: standing}
}

// inboxLine is the first line of words, as far as a row holds.
func inboxLine(words string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(words), "\n")
	runes := []rune(strings.TrimSpace(line))
	return string(runes[:min(len(runes), inboxLineRunes)])
}

// drawn is row with the mark of what it is read from: its task, its
// comment, and the question it sent or answers.
func (v inboxViewing) drawn(g task.InboxGroup, link string, row task.InboxRow) inboxDrawn {
	out := inboxDrawn{InboxRow: v.row(g, link, row), unstarted: row.Unstarted}
	if g.Task == nil || g.Task.Unreadable {
		out.untold = true
		return out
	}
	out.untold = out.Preview != apigen.LinkPreviewRead
	out.outside = g.Task.Outside || row.Comment != nil && row.Comment.Outside
	if row.Move != nil && row.Move.Question != "" {
		out.outside = out.outside || slices.ContainsFunc(g.Task.Questions, func(q task.Asked) bool {
			return q.ID == row.Move.Question && q.Marked()
		})
	}
	return out
}

// row is one row of g. Of a task the reader is not in it says what came
// and when, and nothing that is read from the task.
func (v inboxViewing) row(g task.InboxGroup, link string, row task.InboxRow) apigen.InboxRow {
	out := apigen.InboxRow{
		Id: row.ID, Org: &v.org, OrgName: &v.orgName, At: row.At, Kind: apigen.InboxTask, Link: link,
		Of:   apigen.InboxSubject{Type: apigen.InboxSubjectType(row.OfType), Id: row.OfID},
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewHidden,
		Read: row.Read, Done: row.Done, Later: row.Later,
	}
	if row.OfType == task.OfComment {
		out.Link = link + "#comment=" + row.OfID
	}
	t := g.Task
	if t == nil {
		return out
	}
	if t.Unreadable {
		out.Preview = apigen.LinkPreviewUnavailable
		return out
	}
	// A move or a comment that does not open: its row says nothing that
	// is read from it, and a move has no kind to answer.
	if row.Move != nil && row.Move.Kind == "" || row.Comment != nil && row.Comment.Unreadable {
		out.Preview = apigen.LinkPreviewUnavailable
		return out
	}
	// Who reads a task may comment on it (garam ADR-0475 decision 5).
	out.Preview, out.Title = apigen.LinkPreviewRead, &t.Head.Title
	out.Reply = apigen.InboxReplyComment
	if row.OfType == task.OfComment {
		v.ofComment(&out, row)
	} else if row.Move != nil {
		v.ofMove(&out, *t, link, row)
	}
	return out
}

// company is a row of what was done with the organization's data, which
// says all there is to whoever it is listed to.
func (v inboxViewing) company(g task.InboxGroup, row task.InboxRow) apigen.InboxRow {
	what := apigen.InboxSubjectCompany(row.Company.What)
	return apigen.InboxRow{
		Id: row.ID, Org: &v.org, OrgName: &v.orgName, At: row.At, Kind: apigen.InboxCompany, Link: g.Link,
		Of:    apigen.InboxSubject{Type: apigen.InboxOfCompany, Id: row.OfID, Company: &what},
		Title: &v.orgName, From: v.sender(row.Company.By),
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewRead,
		Read: row.Read, Done: row.Done, Later: row.Later,
	}
}

func (v inboxViewing) ofComment(out *apigen.InboxRow, row task.InboxRow) {
	c := row.Comment
	if c == nil {
		out.Deleted = true
		return
	}
	mentioned := slices.Contains(rules.Mentions(c.Body), v.who)
	out.Of.Mentioned, out.From = &mentioned, v.sender(c.By)
	out.Edited = c.EditedAt != nil && c.EditedAt.After(row.At)
	out.Line = optional(inboxLine(c.Body))
}

func (v inboxViewing) ofMove(out *apigen.InboxRow, t task.State, link string, row task.InboxRow) {
	m := *row.Move
	move := apigen.InboxSubjectMove(m.Kind)
	out.Of.Move, out.From = &move, v.sender(m.By)
	if t.Waits(v.who, m) && !row.Done {
		out.Turn = apigen.InboxTurnYours
	}
	line := m.Note
	if q := t.Sent(m); q != nil {
		out.Link = link + "#question=" + q.ID
		if line == "" {
			line = q.Question.Text
		}
		v.ofQuestion(out, t, *q)
	} else if m.Kind == task.MovedAnswer {
		line = answerWords(t, m.Question)
		out.Link = link + "#question=" + m.Question
	}
	out.Line = optional(inboxLine(line))
}

// ofQuestion draws the question a row sent: its buttons while it is
// open, and how it ended once it is not.
func (v inboxViewing) ofQuestion(out *apigen.InboxRow, t task.State, q task.Asked) {
	if !q.Open() {
		out.Outcome = &apigen.InboxOutcome{TakenBack: q.WithdrawnAt != nil}
		if a := q.Answer; a != nil {
			out.Outcome.At, out.Outcome.By, out.Outcome.Words = a.At, v.sender(a.By), optional(a.Words)
			out.Outcome.Label = optional(pressed(q.Question, a))
		} else {
			out.Outcome.At = *q.WithdrawnAt
		}
		return
	}
	drawn := v.question(t.Head.Task, q)
	out.Ask = &apigen.InboxAsk{Question: &q.ID, Text: inboxLine(drawn.Text), Context: drawn.Context, Multiple: drawn.Multiple, Buttons: drawn.Buttons}
	if drawn.Yours {
		out.Reply = apigen.InboxReplyAnswer
	}
}

// answerWords is what the answer to the question id says: the button
// pressed, or the words.
func answerWords(t task.State, id string) string {
	for _, q := range t.Questions {
		if q.ID != id || q.Answer == nil {
			continue
		}
		return cmp.Or(pressed(q.Question, q.Answer), q.Answer.Words)
	}
	return ""
}

// pressed is the labels of the buttons a presses of q, empty for an
// answer in words.
func pressed(q rules.Question, a *task.Answered) string {
	places := a.Picks
	if a.Button != nil {
		places = []int{*a.Button}
	}
	var labels []string
	for _, b := range places {
		if b >= 0 && b < len(q.Buttons) {
			labels = append(labels, q.Buttons[b].Label)
		}
	}
	return strings.Join(labels, ", ")
}

// inboxOf puts a page of entries into the answer, for a run the rows that
// it is given.
func (s *Server) inboxOf(r *http.Request, out *apigen.Inbox, entries []inboxEntry) error {
	var rows []inboxDrawn
	var more []apigen.ResourceLink
	for _, e := range entries {
		rows = append(rows, e.rows...)
		if e.more {
			more = append(more, e.link)
		}
	}
	rows, err := asGiven(s, r, rows, func(d inboxDrawn) bool { return d.outside })
	if err != nil {
		return err
	}
	out.Rows = make([]apigen.InboxRow, len(rows))
	for i, d := range rows {
		out.Rows[i] = d.InboxRow
	}
	if more != nil {
		out.More = &more
	}
	return nil
}

// ListMyInbox implements apigen.ServerInterface.
func (s *Server) ListMyInbox(w http.ResponseWriter, r *http.Request, params apigen.ListMyInboxParams) {
	out, err := s.myInbox(r, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) myInbox(r *http.Request, params apigen.ListMyInboxParams) (apigen.Inbox, error) {
	var out apigen.Inbox
	who, err := s.inboxPerson(r)
	if err != nil {
		return out, err
	}
	if s.tasks == nil {
		return out, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	ask, err := inboxAskOf(params.Done, params.Unread, params.Link, params.PageSize)
	if err != nil {
		return out, err
	}
	at, err := placesOf(params.PageToken)
	if err != nil {
		return out, err
	}
	for _, c := range at.held {
		if _, err := taskPlaceOf(c); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, who.GRN, params.OnlyOrg, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	read, err := eachOrg(s, r, orgs, params.OnlyOrg != nil, func(r *http.Request, o ownOrg) (inboxPart, error) {
		switch err := s.tasks.Open(r.Context(), o.grn); {
		case errorx.IsKind(err, errorx.KindNotFound):
			return inboxPart{}, errTasksNotMoved
		case err != nil:
			return inboxPart{}, err
		}
		var after *task.Place
		if c := at.after(o.grn.String()); !c.IsZero() {
			p, err := taskPlaceOf(c)
			if err != nil {
				return inboxPart{}, err
			}
			after = &p
		}
		return s.inboxIn(r, &caller{org: o.grn, user: who}, o.name, ask, after)
	}, s.outsidePart(params.OnlyOrg, who, ask, at.after(noOrg)))
	if err != nil {
		return out, err
	}
	out.Orgs, out.OutsideOrgs = read.orgs, read.outside
	parts := make(map[string][]inboxEntry, len(read.values))
	for of, part := range read.values {
		parts[of] = part.entries
		out.Yours += part.yours
		out.Unread += part.unread
	}
	listed, next := mergeParts(parts, ask.size, at,
		func(a, b inboxEntry) int { return a.place.Compare(b.place) },
		func(e inboxEntry) listfilter.Cursor { return taskPlaceCursor(e.place) })
	out.NextPageToken = next
	return out, s.inboxOf(r, &out, listed)
}

// outsidePart reads the part of who's list that is of no organization,
// nil where one organization is asked for.
func (s *Server) outsidePart(only *string, who *user.User, a inboxAsk, from listfilter.Cursor) func(*http.Request) (inboxPart, error) {
	if only != nil {
		return nil
	}
	return func(r *http.Request) (inboxPart, error) {
		after, err := afterOf(from)
		if err != nil {
			return inboxPart{}, err
		}
		return s.outsideInboxIn(r, who, grn.GRN{}, a, after)
	}
}

// afterOf is the place from names, nil at the start.
func afterOf(from listfilter.Cursor) (*task.Place, error) {
	if from.IsZero() {
		return nil, nil
	}
	p, err := taskPlaceOf(from)
	return &p, err
}

// inboxBotCall is a bot's Inbox in one organization, whose tasks are
// moved, asked as the bot.
func (s *Server) inboxBotCall(r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) (*caller, error) {
	who, err := s.inboxBot(r, orgSlug, slug, org.ActionTaskRead)
	if err != nil {
		return nil, err
	}
	// inboxBot holds a delegated token to its scope. The policy service
	// is asked here, for every way in, of the owner with the bot as the
	// actor.
	c := &caller{org: orgGRN(orgSlug), user: who}
	may, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil {
		return nil, err
	}
	if !may {
		return nil, errorx.New(errorx.KindPermissionDenied, "the bot may not read tasks here")
	}
	if s.tasks == nil {
		return nil, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	return c, s.tasks.Open(r.Context(), c.org)
}

// ListBotInbox implements apigen.ServerInterface.
func (s *Server) ListBotInbox(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, params apigen.ListBotInboxParams) {
	out, err := s.botInbox(r, orgSlug, slug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) botInbox(r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, params apigen.ListBotInboxParams) (apigen.Inbox, error) {
	var out apigen.Inbox
	c, err := s.inboxBotCall(r, orgSlug, slug)
	if err != nil {
		return out, err
	}
	o, err := s.orgs.GetOrg(r.Context(), c.org)
	if err != nil {
		return out, err
	}
	ask, err := inboxAskOf(params.Done, params.Unread, params.Link, params.PageSize)
	if err != nil {
		return out, err
	}
	after, err := taskAfter(params.PageToken)
	if err != nil {
		return out, err
	}
	ask.started, ask.ofBot = params.Started, true
	part, err := s.inboxIn(r, c, o.Name, ask, after)
	if err != nil {
		return out, err
	}
	// A bot's rows of no organization are of the copies shared with it.
	var owner grn.GRN
	var reads *user.User
	if !botCredentialPresented(r) && !delegatedPresented(r) {
		if reads, err = s.currentUser(r); err != nil {
			return out, err
		}
		owner = reads.GRN
	}
	outside, err := s.outsideInboxIn(r, c.user, owner, ask, after)
	if err != nil {
		return out, err
	}
	slack, err := s.slackInboxIn(r, c, o.Name, reads, ask, after)
	if err != nil {
		return out, err
	}
	part.unread += outside.unread + slack.unread
	// What is of no organization starts no run.
	if !ask.unstarted() {
		part.entries = append(part.entries, outside.entries...)
	}
	part.entries = append(part.entries, slack.entries...)
	slices.SortStableFunc(part.entries, func(a, b inboxEntry) int { return a.place.Compare(b.place) })
	for _, e := range part.entries {
		for i := range e.rows {
			started := !e.rows[i].unstarted
			e.rows[i].Started = &started
			words := apigen.OutsideWords(e.rows[i].outside || e.rows[i].untold)
			e.rows[i].Outside = &words
		}
	}
	out.Yours, out.Unread = part.yours, part.unread
	entries := part.entries
	if len(entries) > ask.size {
		entries = entries[:ask.size]
		next := taskPlaceCursor(entries[ask.size-1].place).Token()
		out.NextPageToken = &next
	}
	return out, s.inboxOf(r, &out, entries)
}

// inboxMarks reads the marks of body.
func inboxMarks(body apigen.InboxMarks, now time.Time) (task.InboxMarks, error) {
	out := task.InboxMarks{Read: body.Read, Done: body.Done, PutOff: body.Later != nil}
	if len(body.Ids) == 0 || len(body.Ids) > inboxMarkMost {
		return out, errInboxIDs
	}
	if body.Read == nil && body.Done == nil && body.Later == nil {
		return out, errInboxNone
	}
	if body.Later == nil || *body.Later == "" {
		return out, nil
	}
	later, err := time.Parse(time.RFC3339, *body.Later)
	if err != nil || later.After(now.Add(inboxLaterMost)) {
		return out, errInboxLater
	}
	out.Later = &later
	return out, nil
}

// markInbox marks the rows of who that the request names.
func (s *Server) markInbox(w http.ResponseWriter, r *http.Request, of grn.GRN, who *user.User) {
	var body apigen.InboxMarks
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	m, err := inboxMarks(body, time.Now())
	if err == nil && of.IsZero() && m.Done != nil && *m.Done {
		m.Unread, err = s.unreadableTasks(r, who, body.Ids)
	}
	if err == nil && m.Done != nil && *m.Done {
		err = s.callWaits(r, of, who.GRN, body.Ids)
	}
	if err == nil {
		err = s.tasks.Mark(r.Context(), of, who.GRN.String(), body.Ids, m)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unreadableTasks are the organizations of who's rows among ids whose
// tasks the policy service does not let them read.
func (s *Server) unreadableTasks(r *http.Request, who *user.User, ids []string) ([]grn.GRN, error) {
	orgs, err := s.tasks.InboxOrgs(r.Context(), who.GRN.String(), ids)
	if err != nil {
		return nil, err
	}
	var out []grn.GRN
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	for _, of := range orgs {
		may, err := s.allows(probe, &caller{org: of, user: who}, of, org.ActionTaskRead)
		if err != nil {
			return nil, err
		}
		if !may {
			out = append(out, of)
		}
	}
	return out, nil
}

// MarkMyInbox implements apigen.ServerInterface.
func (s *Server) MarkMyInbox(w http.ResponseWriter, r *http.Request) {
	who, err := s.inboxPerson(r)
	if err == nil && s.tasks == nil {
		err = errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.markInbox(w, r, grn.GRN{}, who)
}

// MarkBotInbox implements apigen.ServerInterface.
func (s *Server) MarkBotInbox(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	c, err := s.inboxBotCall(r, orgSlug, slug)
	// The bot alone marks its rows; its owner reads them (garam ADR-0475
	// decision 11).
	if err == nil && !delegatedPresented(r) && !botCredentialPresented(r) {
		err = errorx.New(errorx.KindPermissionDenied, "only the bot marks its Inbox")
	}
	if err == nil {
		err = s.admitBot(r.Context(), c)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.markInbox(w, r, c.org, c.user)
}
