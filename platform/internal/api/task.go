package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The operations on the base's tasks (garam ADR-0475; ADR-0467). The
// policy service is asked of the organization, and the task's own people
// decide the rest. Every route is shut until the organization's tasks
// are moved.

// How many of a task's moves, questions or comments a page holds, and
// how many an hour a bot brings in (ADR-0389).
const (
	taskPageSize        = 100
	taskBotBringsInHour = 30
)

var (
	// errTaskReference is a link or an origin nothing can be read behind.
	errTaskReference = errorx.NewWithCode(errorx.KindNotFound, "task.reference",
		"there is nothing there the caller may read", nil)
	// What the contract requires of a write and a body leaves out.
	errTaskID      = errorx.New(errorx.KindInvalidArgument, "id is required")
	errTaskVersion = errorx.New(errorx.KindInvalidArgument, "version is required, the task's as it was read")
	errTaskReaders = errorx.New(errorx.KindInvalidArgument, "readers is required, empty to leave none")
	errTaskHelpers = errorx.New(errorx.KindInvalidArgument, "helpers is required, empty to leave none")
)

// WithTasks gives the server the store of the base's tasks. A server
// without it answers those routes unavailable.
func (s *Server) WithTasks(store task.Repository) *Server {
	s.tasks = store
	return s
}

// taskCaller is who a task route acts for, held to action in the
// organization.
func (s *Server) taskCaller(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	c, err := s.taskParty(r, orgSlug)
	if err != nil {
		return nil, err
	}
	if c.user.Errand != nil {
		return c, s.mayOnTaskErrand(r, c, action)
	}
	if delegatedPresented(r) || !botCredentialPresented(r) {
		return c, s.authorize(r, c.org, c.user, action)
	}
	// The credential names no scope to hold the action to.
	allowed, err := s.allows(r, c, c.org, action)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, s.denial(r, c, c.org, c.org, action)
	}
	return c, nil
}

// taskParty is a member or a bot of the organization, asked nothing
// yet. A personal bot with its own credential acts for its owner as one
// with a delegated token does, so that it may do nothing they may not
// (ADR-0374 decision 4).
func (s *Server) taskParty(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, s.actor)
	if err != nil || delegatedPresented(r) || !botCredentialPresented(r) {
		return c, err
	}
	b, err := s.registrations.Get(r.Context(), c.user.GRN)
	if err != nil {
		return nil, err
	}
	if b.Owner.ServiceType == user.ServiceType {
		c.user = &user.User{GRN: c.user.GRN, OnBehalfOf: b.Owner}
	}
	return c, nil
}

// taskCall is who a task route acts for: a member or a bot who holds
// action in the organization, whose tasks are moved.
func (s *Server) taskCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, task.Actor, error) {
	c, err := s.taskCaller(r, orgSlug, action)
	if err != nil {
		return nil, task.Actor{}, err
	}
	if s.tasks == nil {
		return nil, task.Actor{}, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	if err := s.tasks.Open(r.Context(), c.org); err != nil {
		return nil, task.Actor{}, err
	}
	by, err := s.taskActor(r, c)
	return c, by, err
}

// taskWrite is taskCall of a route that writes, which counts a bot's.
func (s *Server) taskWrite(r *http.Request, orgSlug apigen.Org, action string) (*caller, task.Actor, error) {
	c, by, err := s.taskCall(r, orgSlug, action)
	if err != nil {
		return nil, task.Actor{}, err
	}
	if err := s.admitBot(r.Context(), c); err != nil {
		return nil, task.Actor{}, err
	}
	return c, by, s.holdToReads(r, c, by)
}

// taskActor is the caller as a task's rules know them.
func (s *Server) taskActor(r *http.Request, c *caller) (task.Actor, error) {
	by := task.Actor{ID: c.user.GRN.String(), Starts: s.taskStarts(r, c)}
	if on := c.user.Errand; on != nil {
		by.Under = &task.ErrandWord{
			Owner: by.ID, Bot: on.Bot.String(), ID: on.ID, Run: on.Run, Session: on.Session, Key: on.Key,
		}
		return by, nil
	}
	if by.Bot = c.user.GRN.ServiceType != user.ServiceType; !by.Bot {
		return by, nil
	}
	by.Run = c.user.BotRun
	if c.user.OnBehalfOf.ServiceType == user.ServiceType {
		by.Owner = c.user.OnBehalfOf.String()
	}
	counted := map[string]bool{}
	by.Admit = func(who []string) error {
		for _, w := range who {
			if counted[w] {
				continue
			}
			if err := s.taskBrings.Check(c.org.String() + " " + by.ID); err != nil {
				return err
			}
			counted[w] = true
		}
		return nil
	}
	// A delegated token is for messages only where its scope says so. A
	// bot's own credential names no scope.
	if delegatedPresented(r) && requireScope(c.user, message.ActionSend) != nil {
		return by, nil
	}
	var err error
	by.Messages, err = s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, message.ActionSend)
	return by, err
}

// taskStarts answers task.Actor.Starts of c: whether the policy service
// lets each of who start a bot, a person by chatting with it and a bot by
// messaging it (garam ADR-0481 decision 8). They are asked of in one
// call, and the writer as every question about c is.
func (s *Server) taskStarts(r *http.Request, c *caller) func(context.Context, string, []string) (bool, error) {
	return func(ctx context.Context, bot string, who []string) (bool, error) {
		target, err := grn.Parse(bot)
		if err != nil {
			return false, errorx.Wrap(err, "stored bot", errorx.KindInternal)
		}
		asked := make([]policydecision.Question, len(who))
		for i, one := range who {
			asker, err := grn.Parse(one)
			if err != nil {
				return false, errorx.Wrap(err, "stored asker", errorx.KindInternal)
			}
			q := policydecision.Question{Subject: asker}
			if botrecord.IsPersonal(asker) {
				// The policy service is told of no personal bot, which is
				// asked about as its owner.
				owner, ok, err := s.ownerOfPersonal(ctx, asker)
				if err != nil || !ok {
					return false, err
				}
				q.Subject = owner
			} else if asker == c.user.GRN {
				q = partiesOf(c.user)
			}
			q.Action, q.Resource, q.Probe = org.ActionBotChat, target, true
			if q.Subject.ServiceType != user.ServiceType {
				q.Action = message.ActionSend
			}
			asked[i] = q
		}
		return s.allowsAll(ctx, asked)
	}
}

// ownerOfPersonal answers who owns a personal bot that is on, and false
// where there is none.
func (s *Server) ownerOfPersonal(ctx context.Context, b grn.GRN) (grn.GRN, bool, error) {
	if s.botRecords == nil {
		return grn.GRN{}, false, nil
	}
	held, err := s.botRecords.GetPersonal(ctx, b)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return grn.GRN{}, false, nil
	}
	if err != nil || held.SwitchedOffAt != nil {
		return grn.GRN{}, false, err
	}
	return held.Owner, true, nil
}

// newTaskBound bounds whom each bot brings into tasks an hour, in this
// process.
func newTaskBound() *operator.Limiter {
	return operator.NewLimiter(operator.LimiterConfig{Limit: taskBotBringsInHour, Window: time.Hour, MaxKeys: 10_000})
}

// taskViewing turns tasks into what the API answers one reader.
type taskViewing struct {
	// run is that the viewer is a run of an errand of who.
	run   bool
	who   string
	names map[string]string
	// looks is of the bots that had errands.
	looks   map[string]botlook.Look
	errands errandViewing
}

func (v taskViewing) person(id string) apigen.TaskPerson {
	p := coworkPerson(id, v.names[id])
	return apigen.TaskPerson{Id: p.Id, Name: p.Name, Bot: p.Bot, Look: lookToAPI(v.looks[id])}
}

func (v taskViewing) optional(id string) *apigen.TaskPerson {
	if id == "" {
		return nil
	}
	p := v.person(id)
	return &p
}

func (v taskViewing) people(ids []string) []apigen.TaskPerson {
	out := make([]apigen.TaskPerson, 0, len(ids))
	for _, id := range ids {
		out = append(out, v.person(id))
	}
	return out
}

func (v taskViewing) move(m task.Moved) apigen.TaskMove {
	return apigen.TaskMove{
		Id: m.ID, Move: apigen.TaskMoveMove(m.Kind), By: v.optional(m.By), For: v.optional(m.For), At: m.At,
		Status: apigen.TaskStatus(m.Status), To: v.optional(m.To), Note: optional(m.Note), Question: optional(m.Question),
	}
}

func (v taskViewing) question(t rules.Task, q task.Asked) apigen.TaskQuestion {
	out := apigen.TaskQuestion{
		Id: q.ID, Text: q.Question.Text, Buttons: make([]apigen.TaskButton, 0, len(q.Question.Buttons)),
		By: v.person(q.By), At: q.At, Yours: q.Open() && t.Answers(v.who, q.By), WithdrawnAt: q.WithdrawnAt, Outside: &q.Outside,
	}
	for _, b := range q.Question.Buttons {
		out.Buttons = append(out.Buttons, apigen.TaskButton{Label: b.Label, Kind: apigen.TaskButtonKind(b.Kind), Note: optional(b.Note)})
	}
	if a := q.Answer; a != nil {
		out.Answer = &apigen.TaskAnswer{Button: a.Button, Words: optional(a.Words), By: v.person(a.By), At: a.At, Outside: &a.Outside}
		if a.Button != nil && *a.Button < len(q.Question.Buttons) {
			out.Answer.Label = &q.Question.Buttons[*a.Button].Label
		}
	}
	return out
}

func (s *Server) taskViewing(r *http.Request, c *caller, ids []string) (taskViewing, error) {
	ids = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(ids))), func(id string) bool { return id == "" })
	out := taskViewing{who: c.user.GRN.String(), run: c.user.Errand != nil, looks: map[string]botlook.Look{}}
	var err error
	if out.names, err = s.cowork.Names(r.Context(), ids); err != nil {
		return out, err
	}
	// A personal bot's name is kept on its errands and nowhere a name is
	// read from.
	bots, err := s.tasks.ErrandBots(r.Context(), c.org, ids)
	for id, b := range bots {
		out.names[id], out.looks[id] = b.Name, b.Look
	}
	return out, err
}

// taskToAPI answers the task as it stands for c.
func (s *Server) taskToAPI(r *http.Request, c *caller, t task.State) (apigen.Task, error) {
	out, err := s.tasksViewed(r, c, []task.State{t})
	if err != nil {
		return apigen.Task{}, err
	}
	out[0].Text = &t.Text
	return out[0], nil
}

// answeredLast is the question of t answered last, nil where none was.
func answeredLast(t task.State) *task.Asked {
	var out *task.Asked
	for i, q := range t.Questions {
		if q.Answer != nil && (out == nil || q.Answer.At.After(out.Answer.At)) {
			out = &t.Questions[i]
		}
	}
	return out
}

// tasksAsAPI is tasksViewed as a list answers it, which says of no task
// who is in it.
func (s *Server) tasksAsAPI(r *http.Request, c *caller, tasks []task.State) ([]apigen.Task, error) {
	out, err := s.tasksViewed(r, c, tasks)
	for i := range out {
		out[i].People = nil
	}
	return out, err
}

// tasksViewed answers tasks of c's organization as they stand for c,
// without their text, asking once what they all take.
func (s *Server) tasksViewed(r *http.Request, c *caller, tasks []task.State) ([]apigen.Task, error) {
	if len(tasks) == 0 {
		return []apigen.Task{}, nil
	}
	o, err := s.orgs.GetOrg(r.Context(), c.org)
	if err != nil {
		return nil, err
	}
	// Whoever reads a task but may not write any is told of no move.
	mayWrite, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskWrite)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, t := range tasks {
		if t.Errand != nil {
			ids = append(ids, t.Errand.Bot, t.Errand.Owner)
			// Whom the owner is told would come to read is named too.
			if q := t.Errand.Question; q != nil && t.Errand.Owner == c.user.GRN.String() {
				for _, p := range q.Pages {
					ids = append(ids, p.Readers...)
				}
			}
		}
		ids = append(ids, t.People...)
		ids = append(ids, t.Readers...)
		ids = append(ids, t.Head.Helpers...)
		ids = append(ids, t.Head.Assignee, t.Head.RequestedBy, t.Head.Accountable, t.Head.Next, t.Last.By, t.Last.For, t.Last.To)
		if answered := answeredLast(t); answered != nil {
			ids = append(ids, answered.By, answered.Answer.By)
		}
	}
	v, err := s.taskViewing(r, c, ids)
	if err != nil {
		return nil, err
	}
	if v.errands, err = s.errandsViewed(r, c, tasks, !o.Errands, mayWrite); err != nil {
		return nil, err
	}
	if v.errands.titles, v.errands.shut, err = s.askedTitles(r, c, tasks); err != nil {
		return nil, err
	}
	starts, err := s.startsViewed(r, c, tasks)
	if err != nil {
		return nil, err
	}
	pages := s.madeInRead(r, c, tasks)
	out := make([]apigen.Task, 0, len(tasks))
	for _, t := range tasks {
		one := v.task(t, c.org.Identifier, o.Name, mayWrite)
		if pages[t.MadeIn] {
			one.MadeIn = &t.MadeIn
		}
		one.Start = startOf(t, starts[t.ID])
		out = append(out, one)
	}
	return out, nil
}

// task is t without its text. mayWrite is that the policy service lets
// the reader write a task of the organization.
func (v taskViewing) task(t task.State, orgSlug, orgName string, mayWrite bool) apigen.Task {
	head := t.Head
	var open int
	for _, q := range t.Questions {
		if q.Open() {
			open++
		}
	}
	readers, people := v.people(t.Readers), v.people(t.People)
	var helpers *[]apigen.TaskPerson
	if len(head.Helpers) > 0 {
		named := v.people(head.Helpers)
		helpers = &named
	}
	out := apigen.Task{
		Org: orgSlug, OrgName: orgName, Id: t.ID, Version: int(t.Version),
		Title: head.Title, Unreadable: optional(t.Unreadable),
		Status: apigen.TaskStatus(head.Status), Stage: apigen.TaskStage(head.ErrandStage(t.ErrandState(), v.who)),
		Assignee: v.person(head.Assignee), RequestedBy: v.person(head.RequestedBy),
		Accountable: v.optional(head.Accountable), Next: v.optional(head.Next),
		Due: optional(head.Due), Origin: optional(head.Origin),
		Links: make([]apigen.ResourceLink, 0, len(t.Links)), Readers: &readers, People: &people,
		Helpers: helpers,
		Last:    v.move(t.Last), Questions: open, Comments: t.Comments, Moves: []apigen.TaskMoveKind{},
		Writes: mayWrite && head.Writes(v.who), Deletes: mayWrite && head.Deletes(v.who),
		CreatedAt: t.MadeAt, DoneAt: t.DoneAt, Outside: &t.Outside,
	}
	if t.Errand != nil {
		out.Errand = v.errand(*t.Errand)
	}
	may := v.mayErrand(head.Assignee)
	out.MayErrand = &may
	for _, l := range t.Links {
		out.Links = append(out.Links, l.String())
	}
	if answered := answeredLast(t); answered != nil {
		q := v.question(head.Task, *answered)
		out.Answered = &q
	}
	if v.run {
		out.Writes, out.Deletes = false, false
	}
	if mayWrite {
		moves := head.MovesOf(v.who)
		if v.run {
			moves = slices.DeleteFunc(moves, func(m rules.Move) bool { return !task.ErrandMoves(m) })
		}
		if out.Writes && !slices.Contains(moves, rules.MoveAssign) {
			moves = append(moves, rules.MoveAssign)
		}
		for _, m := range moves {
			out.Moves = append(out.Moves, apigen.TaskMoveKind(m))
		}
	}
	return out
}

// taskAny is the version of a task whose words the answer gives whoever
// wrote them.
const taskAny = -1

// taskSeen is asked before a write of the task id. A run nobody wrote
// the turn of is refused one that bears the mark, which it may not be
// answered, and gets the version it may write on. Any other gets
// [taskAny].
func (s *Server) taskSeen(r *http.Request, c *caller, by task.Actor, id string) (int64, error) {
	if !withholds(r) {
		return taskAny, nil
	}
	t, err := s.tasks.Read(r.Context(), c.org, by.ID, id)
	if err == nil && t.Outside {
		err = errOutsideWords
	}
	return t.Version, err
}

// writeTaskState answers t to who wrote on its version seen: one write
// further, it holds nothing new that is not theirs.
func (s *Server) writeTaskState(w http.ResponseWriter, r *http.Request, c *caller, status int, seen int64, t task.State, err error) {
	s.answerTask(w, r, c, status, seen, t, err, nil)
}

// writeTaskGiven is [Server.writeTaskState] of a write that made the
// task or linked to it, which also says what its assignee and helpers
// cannot read.
func (s *Server) writeTaskGiven(w http.ResponseWriter, r *http.Request, c *caller, status int, seen int64, t task.State, err error) {
	s.answerTask(w, r, c, status, seen, t, err, append([]string{t.Head.Assignee}, t.Head.Helpers...))
}

func (s *Server) answerTask(w http.ResponseWriter, r *http.Request, c *caller, status int, seen int64, t task.State,
	err error, gave []string,
) {
	if err == nil {
		theirs := seen != taskAny && t.Version <= seen+1
		err = s.givenOne(r, t.Outside && !theirs)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.taskToAPI(r, c, t)
	if err != nil {
		writeError(w, err)
		return
	}
	// An errand's run is answered what its task links, as far as it may
	// read it.
	if c.user.Errand != nil && r.Pattern == "GET /v1/orgs/{org}/tasks/{task}" {
		previews, err := s.errandPreviews(r, c, out.Links)
		if err != nil {
			writeError(w, err)
			return
		}
		out.Previews = &previews
	}
	if unshared := s.unshared(r, c, t, gave, out.Helpers); len(unshared) > 0 {
		out.Unshared = &unshared
	}
	writeJSON(w, status, out)
}

func taskQuestionFromAPI(q *apigen.TaskQuestionDraft) *rules.Question {
	if q == nil {
		return nil
	}
	out := &rules.Question{Text: q.Text}
	if q.Buttons != nil {
		for _, b := range *q.Buttons {
			out.Buttons = append(out.Buttons, rules.Button{Label: b.Label, Kind: rules.ButtonKind(b.Kind), Note: chatQuery(b.Note)})
		}
	}
	return out
}

// taskPageFree refuses an ID a page of the organization has.
func (s *Server) taskPageFree(r *http.Request, orgGRN grn.GRN, id string) error {
	_, err := s.cowork.Node(r.Context(), orgGRN, id)
	switch {
	case errorx.IsKind(err, errorx.KindNotFound):
		return nil
	case err != nil:
		return err
	}
	return task.ErrID
}

// CreateTask implements apigen.ServerInterface.
func (s *Server) CreateTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Id == uuid.Nil {
		writeError(w, errTaskID)
		return
	}
	d := task.Draft{
		ID: body.Id.String(), Title: body.Title, Text: chatQuery(body.Text), Due: chatQuery(body.Due),
		Assignee: chatQuery(body.Assignee), Accountable: chatQuery(body.Accountable), Ask: taskQuestionFromAPI(body.Ask),
	}
	if d.Assignee == "" {
		d.Assignee = by.ID
	}
	if body.Helpers != nil {
		d.Helpers = *body.Helpers
	}
	if body.ForOwner != nil && *body.ForOwner {
		if by.Owner == "" {
			writeError(w, document.ErrForOwner)
			return
		}
		d.RequestedBy = by.Owner
	}
	if body.Links != nil {
		if d.Links, err = s.taskLinks(r, c, *body.Links); err != nil {
			writeError(w, err)
			return
		}
	}
	if d.Origin, err = s.taskOrigin(r, c, chatQuery(body.Origin)); err != nil {
		writeError(w, err)
		return
	}
	if body.MadeIn != nil {
		if d.MadeIn, err = s.writtenPage(r, c, *body.MadeIn); err != nil {
			writeError(w, err)
			return
		}
	}
	if d.Asker, err = s.taskAsker(r, c, by); err != nil {
		writeError(w, err)
		return
	}
	if err := s.taskPageFree(r, c.org, d.ID); err != nil {
		writeError(w, err)
		return
	}
	lines, err := s.namedLines(r, c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	d.Text = document.WithLines(d.Text, lines)
	t, err := s.tasks.Make(r.Context(), c.org, by, d)
	s.writeTaskGiven(w, r, c, http.StatusCreated, 0, t, err)
}

// taskAsker is who asked a bot its organization runs for the task it
// makes: the one person of the turns it holds, read from the turns and
// never from the request. With none or with two there is none (ADR-0467
// decision 10).
func (s *Server) taskAsker(r *http.Request, c *caller, by task.Actor) (string, error) {
	if !by.Bot || by.Owner != "" || s.cards == nil {
		return "", nil
	}
	senders, err := s.cards.Askers(r.Context(), c.org, c.user.GRN)
	if err != nil || len(senders) != 1 {
		return "", err
	}
	return senders[0], nil
}

// GetTask implements apigen.ServerInterface.
func (s *Server) GetTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Read(r.Context(), c.org, by.ID, id)
	s.writeTaskState(w, r, c, http.StatusOK, taskAny, t, err)
}

// ChangeTask implements apigen.ServerInterface.
func (s *Server) ChangeTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Version < 1 {
		writeError(w, errTaskVersion)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if body.Text, err = s.namedText(r, c.org, body.Text); err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Edit(r.Context(), c.org, by, id, task.Edit{
		Version: int64(body.Version), Title: body.Title, Text: body.Text, Due: body.Due, Accountable: body.Accountable,
	})
	s.writeTaskState(w, r, c, http.StatusOK, seen, t, err)
}

// DeleteTask implements apigen.ServerInterface.
func (s *Server) DeleteTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err == nil {
		err = s.tasks.Delete(r.Context(), c.org, by, id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetTaskReaders implements apigen.ServerInterface.
func (s *Server) SetTaskReaders(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskReaders
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	// An empty list takes every reader off, so one left out is refused.
	if body.Readers == nil {
		writeError(w, errTaskReaders)
		return
	}
	if body.Version < 1 {
		writeError(w, errTaskVersion)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.SetReaders(r.Context(), c.org, by, id, body.Readers, int64(body.Version))
	s.writeTaskState(w, r, c, http.StatusOK, seen, t, err)
}

// MoveTask implements apigen.ServerInterface.
func (s *Server) MoveTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskMoveDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Move(r.Context(), c.org, by, id, task.Step{
		Move: rules.Move(body.Move), Over: body.Over, To: chatQuery(body.To), Note: chatQuery(body.Note),
		Ask: taskQuestionFromAPI(body.Ask),
	})
	var gave []string
	if rules.Move(body.Move) == rules.MoveAssign {
		gave = []string{t.Head.Assignee}
	}
	s.answerTask(w, r, c, http.StatusOK, seen, t, err, gave)
}

// SetTaskHelpers implements apigen.ServerInterface.
func (s *Server) SetTaskHelpers(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskHelpers
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	// An empty list takes every helper off, so one left out is refused.
	if body.Helpers == nil {
		writeError(w, errTaskHelpers)
		return
	}
	if body.Version < 1 {
		writeError(w, errTaskVersion)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	cur, err := s.tasks.Read(r.Context(), c.org, by.ID, id)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.SetHelpers(r.Context(), c.org, by, id, body.Helpers, int64(body.Version))
	// Who the write added is asked about what they can read.
	s.answerTask(w, r, c, http.StatusOK, seen, t, err, task.Joined(cur.Head.Task, t.Head.Task))
}

// LinkTask implements apigen.ServerInterface.
func (s *Server) LinkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskLinkDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Version < 1 {
		writeError(w, errTaskVersion)
		return
	}
	link, err := taskLink(c.org, body.Link)
	if err != nil {
		writeError(w, err)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	cur, err := s.tasks.Read(r.Context(), c.org, by.ID, id)
	if err != nil {
		writeError(w, err)
		return
	}
	// A link the task has is not asked again of who may give the task
	// on: they are answered the task as it is.
	has := slices.ContainsFunc(cur.Links, func(l task.Link) bool {
		return l.Target == link.Target && l.Locator == link.Locator
	})
	if has && cur.Head.Writes(by.ID) {
		s.writeTaskGiven(w, r, c, http.StatusOK, seen, cur, nil)
		return
	}
	if err := s.mayLink(r, c, []task.Link{link}); err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Link(r.Context(), c.org, by, id, link, int64(body.Version))
	s.writeTaskGiven(w, r, c, http.StatusOK, seen, t, err)
}

// UnlinkTask implements apigen.ServerInterface.
func (s *Server) UnlinkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID,
	params apigen.UnlinkTaskParams,
) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	if params.Version < 1 {
		writeError(w, errTaskVersion)
		return
	}
	// What is taken off is not checked: it is named as the task has it.
	target, place, _ := strings.Cut(params.Link, "#")
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Unlink(r.Context(), c.org, by, id, task.Link{Target: target, Locator: place}, int64(params.Version))
	s.writeTaskState(w, r, c, http.StatusOK, seen, t, err)
}

// taskPage reads the size and the token of a page. The token is the ID
// of the last one the page before held.
func taskPage(size *apigen.PageSize, token *apigen.PageToken) (int, string, error) {
	p, err := listfilter.ParsePage(size, nil, taskPageSize)
	return p.Size, chatQuery(token), err
}

// ListTaskMoves implements apigen.ServerInterface.
func (s *Server) ListTaskMoves(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, params apigen.ListTaskMovesParams) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	size, after, err := taskPage(params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	moves, err := s.tasks.Moves(r.Context(), c.org, by.ID, id, after, size+1)
	if err != nil {
		writeError(w, err)
		return
	}
	var out apigen.TaskMoveList
	if len(moves) > size {
		moves = moves[:size]
		out.NextPageToken = &moves[size-1].ID
	}
	var ids []string
	for _, m := range moves {
		ids = append(ids, m.By, m.For, m.To)
	}
	if moves, err = asGiven(s, r, moves, func(m task.Moved) bool { return m.Outside }); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.taskViewing(r, c, ids)
	if err != nil {
		writeError(w, err)
		return
	}
	out.Moves = make([]apigen.TaskMove, 0, len(moves))
	for _, m := range moves {
		out.Moves = append(out.Moves, v.move(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// taskQuestions answers questions of the task t.
func (s *Server) taskQuestions(r *http.Request, c *caller, t rules.Task, asked []task.Asked) ([]apigen.TaskQuestion, error) {
	var ids []string
	for _, q := range asked {
		if ids = append(ids, q.By); q.Answer != nil {
			ids = append(ids, q.Answer.By)
		}
	}
	v, err := s.taskViewing(r, c, ids)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.TaskQuestion, 0, len(asked))
	for _, q := range asked {
		out = append(out, v.question(t, q))
	}
	return out, nil
}

// ListTaskQuestions implements apigen.ServerInterface.
func (s *Server) ListTaskQuestions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, params apigen.ListTaskQuestionsParams) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	size, after, err := taskPage(params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Read(r.Context(), c.org, by.ID, id)
	if err != nil {
		writeError(w, err)
		return
	}
	asked := t.Questions
	if after != "" {
		i := slices.IndexFunc(asked, func(q task.Asked) bool { return q.ID == after })
		if i < 0 {
			writeError(w, listfilter.ErrToken)
			return
		}
		asked = asked[i+1:]
	}
	var out apigen.TaskQuestionList
	if len(asked) > size {
		asked = asked[:size]
		out.NextPageToken = &asked[size-1].ID
	}
	if asked, err = asGiven(s, r, asked, task.Asked.Marked); err != nil {
		writeError(w, err)
		return
	}
	if out.Questions, err = s.taskQuestions(r, c, t.Head.Task, asked); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// writeTaskConflict answers err, and with a question that is not open
// the question as it stands, unless it may not be given it.
func (s *Server) writeTaskConflict(w http.ResponseWriter, r *http.Request, c *caller, id, question string, err error) {
	if !errors.Is(err, task.ErrAnswered) && !errors.Is(err, task.ErrQuestionWithdrawn) {
		writeError(w, err)
		return
	}
	t, readErr := s.tasks.Read(r.Context(), c.org, c.user.GRN.String(), id)
	if readErr != nil {
		writeError(w, readErr)
		return
	}
	i := slices.IndexFunc(t.Questions, func(q task.Asked) bool { return q.ID == question })
	if i < 0 || withholds(r) && t.Questions[i].Marked() {
		writeError(w, err)
		return
	}
	if err := s.givenOne(r, t.Questions[i].Marked()); err != nil {
		writeError(w, err)
		return
	}
	// A question that is not open is nobody's to answer.
	stands, readErr := s.taskQuestions(r, c, rules.Task{}, t.Questions[i:i+1])
	if readErr != nil {
		writeError(w, readErr)
		return
	}
	p := problemOf(w, err)
	writeProblem(w, p.Status, apigen.TaskQuestionConflict{
		Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Instance: p.Instance, Kind: p.Kind,
		Reason: p.Reason, Path: p.Path, Resource: p.Resource, Question: &stands[0],
	})
}

// AnswerTaskQuestion implements apigen.ServerInterface.
func (s *Server) AnswerTaskQuestion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, question apigen.QuestionId) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskAnswerDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Answer(r.Context(), c.org, by, id, question, body.Button, chatQuery(body.Words))
	if err != nil {
		s.writeTaskConflict(w, r, c, id, question, err)
		return
	}
	s.writeTaskState(w, r, c, http.StatusOK, seen, t, nil)
}

// WithdrawTaskQuestion implements apigen.ServerInterface.
func (s *Server) WithdrawTaskQuestion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, question apigen.QuestionId) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	seen, err := s.taskSeen(r, c, by, id)
	if err != nil {
		writeError(w, err)
		return
	}
	t, err := s.tasks.Withdraw(r.Context(), c.org, by, id, question)
	if err != nil {
		s.writeTaskConflict(w, r, c, id, question, err)
		return
	}
	s.writeTaskState(w, r, c, http.StatusOK, seen, t, nil)
}

func (v taskViewing) comment(c task.Comment) apigen.TaskComment {
	return apigen.TaskComment{
		Id: c.ID, By: v.person(c.By), For: v.optional(c.For), Body: c.Body, Unreadable: optional(c.Unreadable), At: c.At, EditedAt: c.EditedAt,
		Outside: &c.Outside,
	}
}

// writeTaskComment answers who wrote it their own comment.
func (s *Server) writeTaskComment(w http.ResponseWriter, r *http.Request, c *caller, status int, said task.Comment, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.taskViewing(r, c, []string{said.By, said.For})
	if err != nil {
		writeError(w, err)
		return
	}
	saysOwn(r)
	writeJSON(w, status, v.comment(said))
}

// ListTaskComments implements apigen.ServerInterface.
func (s *Server) ListTaskComments(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, params apigen.ListTaskCommentsParams) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	size, after, err := taskPage(params.PageSize, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	said, err := s.tasks.Comments(r.Context(), c.org, by.ID, id, after, size+1)
	if err != nil {
		writeError(w, err)
		return
	}
	var out apigen.TaskCommentList
	if len(said) > size {
		said = said[:size]
		next := said[size-1].Next
		out.NextPageToken = &next
	}
	// A comment marked since the run was heard is read here, and may be
	// deleted before its next request, so it marks the run now.
	if on := c.user.Errand; on != nil && on.Task != "" && slices.ContainsFunc(said, func(m task.Comment) bool { return m.Outside }) {
		if err := s.tasks.MarkErrand(r.Context(), c.user.GRN.String(), on.ID); err != nil {
			writeError(w, err)
			return
		}
	}
	if said, err = asGiven(s, r, said, func(m task.Comment) bool { return m.Outside }); err != nil {
		writeError(w, err)
		return
	}
	ids := make([]string, 0, len(said))
	for _, m := range said {
		ids = append(ids, m.By, m.For)
	}
	v, err := s.taskViewing(r, c, ids)
	if err != nil {
		writeError(w, err)
		return
	}
	out.Comments = make([]apigen.TaskComment, 0, len(said))
	for _, m := range said {
		out.Comments = append(out.Comments, v.comment(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// CommentTask implements apigen.ServerInterface.
func (s *Server) CommentTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskCommentDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Id == uuid.Nil {
		writeError(w, errTaskID)
		return
	}
	if strings.TrimSpace(body.Body) != "" {
		words, err := s.namedText(r, c.org, &body.Body)
		if err != nil {
			writeError(w, err)
			return
		}
		body.Body = *words
	}
	said, err := s.tasks.Comment(r.Context(), c.org, by, id, body.Id.String(), body.Body)
	s.writeTaskComment(w, r, c, http.StatusCreated, said, err)
}

// ChangeTaskComment implements apigen.ServerInterface.
func (s *Server) ChangeTaskComment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, comment apigen.TaskCommentID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskCommentChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(body.Body) != "" {
		words, err := s.namedText(r, c.org, &body.Body)
		if err != nil {
			writeError(w, err)
			return
		}
		body.Body = *words
	}
	said, err := s.tasks.ChangeComment(r.Context(), c.org, by, id, comment, body.Body)
	s.writeTaskComment(w, r, c, http.StatusOK, said, err)
}

// DeleteTaskComment implements apigen.ServerInterface.
func (s *Server) DeleteTaskComment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID, comment apigen.TaskCommentID) {
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskRead)
	if err == nil {
		err = s.tasks.DeleteComment(r.Context(), c.org, by, id, comment)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
