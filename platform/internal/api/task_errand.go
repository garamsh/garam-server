package api

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The errand of a task (garam ADR-0398, ADR-0475 decision 18). Only the
// assignee gives it and takes it back, signed in themselves.

// errandCaller is the assignee's session on a task route of an
// organization whose tasks are moved. The contract takes a session
// alone, so no bot's credential and no token is read here.
func (s *Server) errandCaller(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, s.currentUser)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	if s.tasks == nil {
		return nil, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	return c, s.tasks.Open(r.Context(), c.org)
}

// GiveTaskToMyBot has a personal bot of the caller's do a task that is
// theirs.
func (s *Server) GiveTaskToMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, err := s.errandCaller(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskErrandDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	may, err := s.allows(r, c, c.org, org.ActionTaskErrand)
	if err == nil && !may {
		err = task.ErrErrandForbidden
	}
	if err != nil {
		writeError(w, err)
		return
	}
	d := task.ErrandDraft{ID: body.Id.String(), Bot: body.Bot, Over: body.Over, Replaces: chatQuery(body.Replaces)}
	t, err := s.tasks.GiveErrand(r.Context(), c.org, c.user.GRN.String(), id, d)
	if errors.Is(err, task.ErrErrands) {
		// Those its owner reads no more end, and it is counted again.
		ended, failed := s.endUnreadTaskErrands(r, func(task.OwnErrand) bool { return true })
		switch {
		case failed != nil:
			err = failed
		case ended:
			t, err = s.tasks.GiveErrand(r.Context(), c.org, c.user.GRN.String(), id, d)
		}
	}
	s.writeTaskState(w, r, c, http.StatusOK, taskAny, t, err)
}

// TakeTaskFromMyBot takes a task of the caller's back from their bot. It
// is served where the organization turned errands off.
func (s *Server) TakeTaskFromMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, err := s.errandCaller(r, orgSlug, org.ActionTaskRead)
	if err == nil {
		err = s.tasks.TakeBackErrand(r.Context(), c.org, c.user.GRN.String(), id)
	} else if _, failed := s.endUnreadTaskErrands(r, func(e task.OwnErrand) bool {
		return e.Org == orgGRN(orgSlug) && strings.EqualFold(e.Task, id)
	}); failed != nil {
		err = failed
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// endUnreadTaskErrands ends the errands of tasks, among those which
// picks of the caller's live ones, of an organization whose tasks they
// read no more, and reports whether it ended any. Nobody could take
// such a task back or start it, and it counts among their 50. Where
// membership or the policy service answers no read either way, the
// errand stands.
func (s *Server) endUnreadTaskErrands(r *http.Request, which func(task.OwnErrand) bool) (bool, error) {
	u, err := s.currentUser(r)
	if err != nil || s.tasks == nil {
		// Whoever is not signed in has no errands to end.
		return false, nil
	}
	live, err := s.tasks.LiveErrands(r.Context(), u.GRN.String())
	if err != nil {
		return false, err
	}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	refused := map[grn.GRN]bool{}
	var ended bool
	for _, e := range live {
		if !which(e) {
			continue
		}
		no, asked := refused[e.Org]
		if !asked {
			c, err := s.coworkIn(r, e.Org.Identifier, s.currentUser)
			if err == nil {
				var may bool
				may, err = s.allows(probe, c, c.org, org.ActionTaskRead)
				no = err == nil && !may
			}
			if err != nil {
				slog.WarnContext(r.Context(), "an errand is left as it is",
					slog.String("errand", e.ID), slog.String("error", err.Error()))
			}
			refused[e.Org] = no
		}
		if !no {
			continue
		}
		if err := s.tasks.EndErrand(r.Context(), u.GRN.String(), e.ID, task.ErrandUnreadable); err != nil {
			return ended, err
		}
		ended = true
	}
	return ended, nil
}

// errandViewing is what the reader may know and do of errands, asked
// once for all the tasks of an answer.
type errandViewing struct {
	// may is what a task the reader is assigned answers, and empty
	// where the reader is no person in their own session.
	may apigen.TaskMayErrand
	// statuses is that the reader may see what a bot is doing.
	statuses bool
	// titles is of the pages the reader's bots ask them about that
	// they may read.
	titles map[string]string
	// shut are those of them the bot asks to read on which a policy
	// forbids the reader errands.
	shut map[string]bool
	// own is that the reader is a person who calls themself: what an
	// owner alone is told is theirs then.
	own bool
}

// errandsViewed asks the policy service what c may know and do of the
// errands of tasks. off is that the organization turned errands off, and
// writes that c may write its tasks.
func (s *Server) errandsViewed(r *http.Request, c *caller, tasks []task.State, off, writes bool) (errandViewing, error) {
	out := errandViewing{own: inOwnSession(c.user)}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	who := c.user.GRN.String()
	var mine, statuses bool
	for _, t := range tasks {
		mine = mine || c.user.InPerson() && t.Head.Assignee == who
		e := t.ErrandState()
		statuses = statuses || e == rules.ErrandWaiting || e == rules.ErrandWorking
	}
	switch {
	case !mine:
	case off:
		out.may = apigen.TaskMayErrandOff
	case !writes:
		out.may = apigen.TaskMayErrandForbidden
	default:
		may, err := s.allows(probe, c, c.org, org.ActionTaskErrand)
		if err != nil {
			return out, err
		}
		if out.may = apigen.TaskMayErrandForbidden; may {
			out.may = apigen.TaskMayErrandYes
		}
	}
	if statuses {
		seen, err := s.allows(probe, c, c.org, org.ActionPresenceRead)
		if err != nil {
			return out, err
		}
		out.statuses = seen
	}
	return out, nil
}

// errand is a task's live errand as the reader may know it: whether the
// bot waits or works is a status, and since when is its owner's alone.
func (v taskViewing) errand(e task.Errand) *apigen.TaskErrand {
	bot := v.person(e.Bot)
	// The name and look it had when it was picked, which are kept though
	// the bot is changed or gone.
	bot.Name, bot.Look = e.BotName, lookToAPI(e.BotLook)
	out := &apigen.TaskErrand{Id: e.ID, Bot: bot, Owner: v.person(e.Owner), State: apigen.TaskErrandState(e.State)}
	if !v.errands.statuses && (e.State == rules.ErrandWaiting || e.State == rules.ErrandWorking) {
		out.State = apigen.TaskErrandGiven
	}
	if v.who == e.Owner {
		out.Since, out.Run = &e.Since, &e.Runs
	}
	out.Question = v.errandAsked(e, bot)
	return out
}

// errandAsked is what the errand's owner was asked last. Only they, in
// their own session, are told it is theirs to answer.
func (v taskViewing) errandAsked(e task.Errand, bot apigen.TaskPerson) *apigen.TaskErrandQuestion {
	q := e.Question
	if q == nil {
		return nil
	}
	out := &apigen.TaskErrandQuestion{
		Id: q.ID, Kind: apigen.TaskErrandQuestionKind(q.Kind), Text: optional(q.Asks.Text), By: bot, At: q.At,
		Yours: v.who == e.Owner && q.Answer == nil && e.State == rules.ErrandAsking && v.errands.may == apigen.TaskMayErrandYes,
	}
	if q.Kind == task.ErrandAsksQuestion {
		out.Context = optional(q.Asks.Context)
		buttons := make([]apigen.TaskButton, 0, len(q.Asks.Buttons))
		for _, b := range q.Asks.Buttons {
			buttons = append(buttons, apigen.TaskButton{Label: b.Label, Kind: apigen.TaskButtonKind(b.Kind), Note: optional(b.Note)})
		}
		out.Buttons = &buttons
	}
	owns := v.errands.own && v.who == e.Owner
	if q.Kind == task.ErrandAsksCopy && owns {
		out.Length, out.Skill = &q.Length, optional(q.Skill)
	}
	if b := q.HandedBack; b != nil {
		out.HandedBack = &apigen.ErrandHandBack{Done: b.Done, Left: b.Left, Why: b.Why}
	}
	if out.Yours {
		presses := v.taskPresses(*q)
		out.Presses = &presses
	}
	if owns {
		v.askedPages(out, *q)
	}
	if a := q.Answer; a != nil {
		out.Answer = zeroed(out.Answer)
		if a.Press != "" {
			press := apigen.TaskErrandQuestionAnswerPress(a.Press)
			out.Answer.Press = &press
		}
		out.Answer.By, out.Answer.At, out.Answer.Button, out.Answer.Words = v.person(e.Owner), a.At, a.Button, optional(a.Words)
		if a.Button != nil && *a.Button < len(q.Asks.Buttons) {
			out.Answer.Label = &q.Asks.Buttons[*a.Button].Label
		}
	}
	return out
}

// taskPresses are the buttons of garam's own that the owner may answer
// q with now.
func (v taskViewing) taskPresses(q task.ErrandQuestion) []apigen.TaskErrandQuestionPresses {
	out := []apigen.TaskErrandQuestionPresses{}
	lets := q.Takes(task.ErrandAnswer{Press: task.ErrandLet}) == nil
	for _, p := range q.Pages {
		if !p.Task {
			_, reads := v.errands.titles[p.Page]
			lets = lets && reads && !v.errands.shut[p.Page]
		}
	}
	if lets {
		out = append(out, apigen.TaskErrandLet)
	}
	if q.Takes(task.ErrandAnswer{Press: task.ErrandStartOver}) == nil {
		out = append(out, apigen.TaskErrandStartOver)
	}
	return out
}

// askedPages puts the pages of q and who would come to read them into
// out, which is the owner's alone.
func (v taskViewing) askedPages(out *apigen.TaskErrandQuestion, q task.ErrandQuestion) {
	if len(q.Pages) == 0 {
		return
	}
	pages := zeroed(out.Pages)
	var readers []string
	for _, p := range q.Pages {
		readers = append(readers, p.Readers...)
		if p.Task {
			out.Task = new(true)
			continue
		}
		title, reads := v.errands.titles[p.Page]
		page := zeroedItem(*pages)
		page.Id, page.Title = p.Page, title
		if !reads {
			page.Unreadable = new(true)
		}
		*pages = append(*pages, page)
	}
	if len(*pages) > 0 {
		out.Pages = pages
	}
	if q.Many {
		return
	}
	slices.Sort(readers)
	told := zeroed(out.Readers)
	*told = (*told)[:0]
	for _, who := range slices.Compact(readers) {
		if who == document.ReadersUncountedWord {
			continue
		}
		reader := zeroedItem(*told)
		switch who {
		case document.ReadersOrg:
			reader.Kind = apigen.TaskErrandReaderOrganization
		case document.ReadersLink:
			reader.Kind = apigen.TaskErrandReaderLink
		default:
			name, id := v.person(who).Name, who
			reader.Kind, reader.Id, reader.Name = apigen.TaskErrandReaderPerson, &id, &name
			if g, err := grn.Parse(who); err == nil && g.ServiceType == org.ServiceTypeGroup {
				reader.Kind = apigen.TaskErrandReaderTeam
			}
		}
		*told = append(*told, reader)
	}
	out.Readers = told
}

// zeroedItem is a new value of an element of the slice s, which the
// generated code leaves without a name.
func zeroedItem[T any](s []T) (out T) { return out }

// zeroed is a new value of the type of p, which the generated code
// leaves without a name.
func zeroed[T any](*T) *T { return new(T) }

// mayErrand is whether the reader may have a bot of theirs do a task
// whose assignee is given.
func (v taskViewing) mayErrand(assignee string) apigen.TaskMayErrand {
	if v.errands.may == "" || assignee != v.who {
		return apigen.TaskMayErrandNotAssignee
	}
	return v.errands.may
}
