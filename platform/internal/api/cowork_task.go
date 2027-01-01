package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The operations on one task (garam ADR-0377, ADR-0381): a page with an
// assignee, what happened to it and what was asked with it. Whose move
// each is, lib/cowork says; whether the caller may read or write the
// page, the policy service. None of them wakes a bot.

// taskViewer turns tasks into what the API answers one reader.
type taskViewer struct {
	who   string
	names map[string]string
	orgs  map[grn.GRN]string
	// writes are the pages the reader may write.
	writes map[string]bool
	// statuses are the organizations whose statuses the reader may see.
	statuses map[grn.GRN]bool
	// inPerson is whether the reader is a person in their own session,
	// and titles what the pages their errands ask about are called.
	inPerson bool
	titles   map[grn.GRN]string
	// shut are those a policy forbids the reader errands on.
	shut map[grn.GRN]bool
	// errands says of each page whether the reader may have a bot of
	// theirs do its task.
	errands map[string]apigen.CoworkMayErrand
}

func (v taskViewer) person(id string) apigen.CoworkTaskPerson { return coworkPerson(id, v.names[id]) }

func (v taskViewer) optional(id string) *apigen.CoworkTaskPerson {
	if id == "" {
		return nil
	}
	p := v.person(id)
	return &p
}

func (v taskViewer) move(m document.Moved) apigen.CoworkTaskMove {
	by := v.person(m.By)
	var on *apigen.CoworkTaskPerson
	if m.On != nil {
		by, on = errandBot(m.On.Bot, m.On.BotName, m.On.BotLook), v.optional(m.On.Owner)
	}
	return apigen.CoworkTaskMove{
		For: on, Id: m.ID, Move: apigen.CoworkTaskMoveMove(m.Kind), By: by, At: m.At, Status: apigen.CoworkStatus(m.Status),
		To: v.optional(m.To), Note: optional(m.Note), Question: optional(m.Question),
	}
}

func buttonsToAPI(buttons []cowork.Button) []apigen.CoworkButton {
	out := make([]apigen.CoworkButton, 0, len(buttons))
	for _, b := range buttons {
		out = append(out, apigen.CoworkButton{Label: b.Label, Kind: apigen.CoworkButtonKind(b.Kind), Note: optional(b.Note)})
	}
	return out
}

// question is a question asked with the task t.
func (v taskViewer) question(t cowork.Task, q document.Asked) apigen.CoworkQuestion {
	out := apigen.CoworkQuestion{
		Id: q.ID, Text: q.Question.Text, Buttons: buttonsToAPI(q.Question.Buttons),
		By: v.person(q.By), At: q.At, Yours: q.Open() && t.Answers(v.who, q.By), WithdrawnAt: q.WithdrawnAt,
	}
	if a := q.Answer; a != nil {
		out.Answer = &apigen.CoworkAnswer{Button: a.Button, Words: optional(a.Words), By: v.person(a.By), At: a.At}
		if a.Button != nil && *a.Button < len(q.Question.Buttons) {
			out.Answer.Label = &q.Question.Buttons[*a.Button].Label
		}
	}
	return out
}

func (v taskViewer) task(p document.TaskPage) (apigen.CoworkTask, error) {
	t, values := p.Task, p.Node.Built()
	out := apigen.CoworkTask{
		Org: p.Org.Identifier, OrgName: v.orgs[p.Org], Page: p.Node.ID, Title: p.Node.Title,
		Status: apigen.CoworkStatus(document.StatusOf(t)), Stage: apigen.CoworkTaskStage(p.Stage(v.who)),
		Assignee: v.person(t.Assignee), RequestedBy: v.person(t.RequestedBy), Accountable: v.optional(t.Accountable), Next: v.optional(t.Next),
		Origin: optional(values[cowork.PropertyOrigin].String()), Last: v.move(p.Last), Moves: []apigen.CoworkTaskMoveKind{},
		Later: p.Later, DoneAt: p.DoneAt,
	}
	if due := values[cowork.PropertyDue]; !due.Empty() {
		d, err := convert[apigen.CoworkDateValue](due)
		if err != nil {
			return out, err
		}
		out.Due = &d
	}
	for _, q := range p.Questions {
		if q.Open() {
			out.Questions++
		}
	}
	if q := p.LastAnswered(); q != nil {
		answered := v.question(t, *q)
		out.Answered = &answered
	}
	if p.Errand != nil {
		out.Errand = v.errand(*p.Errand)
	}
	if may, asked := v.errands[p.Node.ID]; asked {
		out.MayErrand = &may
	}
	if v.writes[p.Node.ID] {
		for _, m := range append(t.MovesOf(v.who), cowork.MoveAssign) {
			out.Moves = append(out.Moves, apigen.CoworkTaskMoveKind(m))
		}
	}
	return out, nil
}

// namesOf are whom a task names, wherever it does.
func namesOf(p document.TaskPage) []string {
	ids := append(document.People(p.Task), p.Last.By, p.Last.To)
	if q := p.LastAnswered(); q != nil {
		ids = append(ids, q.By, q.Answer.By)
	}
	if p.Last.On != nil {
		ids = append(ids, p.Last.On.Owner)
	}
	if p.Errand != nil && p.Errand.Question != nil {
		ids = append(ids, readersOf(*p.Errand.Question)...)
	}
	return ids
}

// viewer answers who's viewer over ids.
func (s *Server) viewer(r *http.Request, who *user.User, ids []string) (taskViewer, error) {
	v := taskViewer{who: who.GRN.String(), inPerson: who.InPerson()}
	ids = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(ids))), func(id string) bool { return id == "" })
	var err error
	v.names, err = s.cowork.Names(r.Context(), ids)
	return v, err
}

// tasksToAPI answers tasks who may read as they stand for who. Which of
// them who may write is the policy service's answer alone, and not a
// token's scope: a bot that reads its Inbox by a token for reading is
// told what it may do about what is there.
func (s *Server) tasksToAPI(r *http.Request, who *user.User, pages []document.TaskPage) ([]apigen.CoworkTask, error) {
	out := make([]apigen.CoworkTask, 0, len(pages))
	if len(pages) == 0 {
		return out, nil
	}
	byOrg := map[grn.GRN][]document.TaskPage{}
	for _, p := range pages {
		byOrg[p.Org] = append(byOrg[p.Org], p)
	}
	for o, of := range byOrg {
		if err := s.cowork.ReadErrandQuestions(r.Context(), o, of); err != nil {
			return nil, err
		}
	}
	var ids []string
	orgs, errands, offs := map[grn.GRN]string{}, map[grn.GRN]bool{}, map[grn.GRN]bool{}
	for _, p := range pages {
		errands[p.Org] = errands[p.Org] || p.Errand != nil
		ids = append(ids, namesOf(p)...)
		if _, ok := orgs[p.Org]; !ok {
			o, err := s.orgs.GetOrg(r.Context(), p.Org)
			if err != nil {
				return nil, err
			}
			orgs[p.Org], offs[p.Org] = o.Name, !o.Errands
		}
	}
	// Who is named, what may be written and be done by a bot, whose
	// statuses are seen and what an errand asks about rest on the pages
	// alone, and not on each other.
	var v taskViewer
	var statuses map[grn.GRN]bool
	var mays map[string]apigen.CoworkMayErrand
	var titles map[grn.GRN]string
	var shut map[grn.GRN]bool
	written := map[string]bool{}
	err := sideBySide(r,
		func(r *http.Request) (err error) {
			v, err = s.viewer(r, who, ids)
			return err
		},
		func(r *http.Request) error {
			writes, err := visible(s, r, &caller{user: who}, org.ActionDocumentWrite, pages, func(p document.TaskPage) grn.GRN { return docOf(p.Org, p.Node.ID) })
			if err != nil {
				return err
			}
			for _, p := range writes {
				written[p.Node.ID] = true
			}
			mays, err = s.mayErrands(r, who, pages, offs, written)
			return err
		},
		func(r *http.Request) (err error) {
			statuses, err = s.statusesSeen(r, who, errands)
			return err
		},
		func(r *http.Request) (err error) {
			titles, shut, err = s.errandTitles(r, who, pages)
			return err
		},
	)
	if err != nil {
		return nil, err
	}
	v.orgs, v.writes, v.statuses = orgs, written, statuses
	v.errands, v.titles, v.shut = mays, titles, shut
	for _, p := range pages {
		t, err := v.task(p)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// taskOn is the task of the page id, which the caller may read.
func (s *Server) taskOn(r *http.Request, c *caller, id string) (apigen.CoworkTask, error) {
	pages, err := s.cowork.Tasks(r.Context(), c.org, c.user.GRN.String(), []string{id})
	if err != nil {
		return apigen.CoworkTask{}, err
	}
	if len(pages) == 0 {
		n, err := s.cowork.Node(r.Context(), c.org, id)
		switch {
		case err != nil:
			return apigen.CoworkTask{}, err
		case n.TrashedAt != nil:
			return apigen.CoworkTask{}, document.ErrTrashed
		}
		return apigen.CoworkTask{}, cowork.ErrTask
	}
	out, err := s.tasksToAPI(r, c.user, pages)
	if err != nil {
		return apigen.CoworkTask{}, err
	}
	return out[0], nil
}

func (s *Server) writeTask(w http.ResponseWriter, r *http.Request, c *caller, status int, id string) {
	t, err := s.taskOn(r, c, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, t)
}

func questionFromAPI(q *apigen.CoworkQuestionDraft) *cowork.Question {
	if q == nil {
		return nil
	}
	out := &cowork.Question{Text: q.Text}
	if q.Buttons != nil {
		for _, b := range *q.Buttons {
			out.Buttons = append(out.Buttons, cowork.Button{Label: b.Label, Kind: cowork.ButtonKind(b.Kind), Note: chatQuery(b.Note)})
		}
	}
	return out
}

// originOf reads what a task is made from, which the caller may read:
// one they may not, and one that is not there, are refused alike.
func (s *Server) originOf(r *http.Request, c *caller, text string) (string, error) {
	if text == "" {
		return "", nil
	}
	o, err := cowork.ParseOrigin(text)
	if err != nil {
		return "", err
	}
	if o.Page != "" {
		page, err := documentGRN(c.org, o.Page)
		if err != nil {
			return "", document.ErrTaskOrigin
		}
		reads, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, page, org.ActionDocumentRead)
		if err != nil {
			return "", err
		}
		if !reads {
			return "", document.ErrTaskOrigin
		}
		switch _, err := s.cowork.Node(r.Context(), c.org, o.Page); {
		case errors.Is(err, document.ErrUnknownNode):
			return "", document.ErrTaskOrigin
		case err != nil:
			return "", err
		}
	}
	held := true
	switch {
	case o.Kind != cowork.OriginPage:
		held, err = s.cowork.HoldsOrigin(r.Context(), c.org, c.user.GRN.String(), o)
	case o.ID != "":
		var page document.PageBlocks
		page, err = s.cowork.Blocks(r.Context(), c.org, o.Page, "")
		held = slices.ContainsFunc(page.Blocks, func(b document.Block) bool { return b.ID == o.ID })
	}
	if err != nil {
		return "", err
	}
	if !held {
		return "", document.ErrTaskOrigin
	}
	return o.String(), nil
}

// taskDraft reads a task to be made. Whom its page is shared with is
// left to the caller.
func (s *Server) taskDraft(r *http.Request, c *caller, body apigen.CoworkTaskDraft) (document.TaskDraft, error) {
	me := c.user.GRN.String()
	out := document.TaskDraft{
		Page: document.NodeDraft{Parent: chatQuery(body.Parent), Title: body.Title, Kind: document.NodePage, Properties: document.Properties{}},
		// A task with no body says nothing: it is not the template of the
		// page it goes under.
		Assignee: cmp.Or(chatQuery(body.Assignee), me), RequestedBy: me, Ask: questionFromAPI(body.Ask),
	}
	text := chatQuery(body.Body)
	out.Page.Body = &text
	if body.Due != nil {
		due, err := json.Marshal(cowork.DateValue(cowork.Date{Start: body.Due.Time, Day: true}))
		if err != nil {
			return out, errorx.Wrap(err, "a task's due date", errorx.KindInternal)
		}
		out.Page.Properties[string(cowork.PropertyDue)] = due
	}
	if body.ForOwner != nil && *body.ForOwner {
		if c.user.OnBehalfOf.IsZero() || c.user.OnBehalfOf.ServiceType != user.ServiceType {
			return out, document.ErrForOwner
		}
		out.RequestedBy = c.user.OnBehalfOf.String()
	}
	var err error
	out.Origin, err = s.originOf(r, c, chatQuery(body.Origin))
	return out, err
}

// CreateCoworkTask makes a page that is a task and gives it to someone.
func (s *Server) CreateCoworkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkMaker(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkTaskDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayUnder(r, c, chatQuery(body.Parent), org.ActionDocumentWrite); err != nil {
		writeError(w, err)
		return
	}
	if err := s.admitBot(r.Context(), c); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.taskDraft(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.namedDraft(r, c.org, &d.Page); err != nil {
		writeError(w, err)
		return
	}
	var manager grn.GRN
	if d.Page.Parent == "" {
		var asked bool
		if manager, asked, err = s.managerOf(r, c); err != nil {
			writeError(w, err)
			return
		}
		if asked {
			d.RequestedBy, d.Asker = manager.String(), manager.String()
		}
	}
	ctx, raised := s.recording(r.Context())
	var made document.Node
	give := func(given document.Given) (err error) {
		d.Page.Given = given
		made, err = s.cowork.MakeTask(ctx, c.org, c.user.GRN.String(), d)
		return err
	}
	if d.Page.Parent != "" {
		err = s.giving(r, c, d.Page.Parent, d.Assignee, give)
	} else {
		// One under no page is reached by those listed, the assignee among
		// them, so there is nobody to ask about.
		err = s.asking(func() (given document.Given, err error) {
			if d.Listed, given, err = s.listedFor(r, c, manager, d.Assignee); err == nil {
				err = mayGiveTo(c, d.Assignee)
			}
			return given, err
		}, give)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	if s.ownAlone(r, c.user) {
		s.writeSaidTask(w, r, c, http.StatusCreated, made.ID, saidTask{title: d.Page.Title, assignee: d.Assignee, requestedBy: d.RequestedBy, to: d.Assignee})
		return
	}
	s.writeTask(w, r, c, http.StatusCreated, made.ID)
}

// GetCoworkTask answers where a task stands for the caller.
func (s *Server) GetCoworkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// ListCoworkPageTasks answers the tasks a page's body names, without
// those the caller may not read.
func (s *Server) ListCoworkPageTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	links, err := visible(s, r, c, org.ActionDocumentRead, document.NodeLinks(n.Body), func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		writeError(w, err)
		return
	}
	var pages []document.TaskPage
	for chunk := range slices.Chunk(links, document.MaxBodyTasks) {
		found, err := s.cowork.Tasks(r.Context(), c.org, c.user.GRN.String(), chunk)
		if err != nil {
			writeError(w, err)
			return
		}
		if pages = append(pages, found...); len(pages) >= document.MaxBodyTasks {
			pages = pages[:document.MaxBodyTasks]
			break
		}
	}
	pages, err = asGiven(s, r, pages, unkept)
	if err != nil {
		writeError(w, err)
		return
	}
	tasks, err := s.tasksToAPI(r, c.user, pages)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkPageTasks{Tasks: tasks})
}

// questionsToAPI answers questions of a page's task t.
func (s *Server) questionsToAPI(r *http.Request, who *user.User, t cowork.Task, asked []document.Asked) ([]apigen.CoworkQuestion, error) {
	var ids []string
	for _, q := range asked {
		if ids = append(ids, q.By); q.Answer != nil {
			ids = append(ids, q.Answer.By)
		}
	}
	v, err := s.viewer(r, who, ids)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.CoworkQuestion, 0, len(asked))
	for _, q := range asked {
		out = append(out, v.question(t, q))
	}
	return out, nil
}

// ListCoworkQuestions answers every question asked on a page.
func (s *Server) ListCoworkQuestions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	asked, err := s.cowork.Questions(r.Context(), c.org, id)
	if err == nil {
		asked, err = asGiven(s, r, asked, unkept)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.questionsToAPI(r, c.user, document.TaskOf(n), asked)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkQuestionList{Questions: out})
}

// writeQuestionRefusal answers err with the question as it stands where
// its own state is why, so whoever came second reads the answer.
func (s *Server) writeQuestionRefusal(w http.ResponseWriter, r *http.Request, c *caller, stands *document.Asked, err error) {
	if stands == nil || s.ownAlone(r, c.user) || !errors.Is(err, document.ErrAnswered) && !errors.Is(err, document.ErrQuestionWithdrawn) {
		writeError(w, err)
		return
	}
	// A question that is not open is nobody's to answer, whatever became
	// of its task.
	questions, readErr := s.questionsToAPI(r, c.user, cowork.Task{}, []document.Asked{*stands})
	if readErr != nil {
		writeError(w, readErr)
		return
	}
	p := problemOf(w, err)
	writeProblem(w, p.Status, apigen.CoworkQuestionConflict{
		Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Instance: p.Instance, Kind: p.Kind,
		Reason: p.Reason, Path: p.Path, Resource: p.Resource, Question: &questions[0],
	})
}

// AnswerCoworkQuestion keeps the caller's answer to a question, once.
func (s *Server) AnswerCoworkQuestion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, question apigen.QuestionId) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkAnswerDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if (body.Button == nil) == (body.Words == nil) {
		writeError(w, cowork.ErrAnswer)
		return
	}
	if err := s.admitBot(r.Context(), c); err != nil {
		writeError(w, err)
		return
	}
	ctx, err := s.goingOn(r, c, question)
	if err != nil {
		writeError(w, err)
		return
	}
	stands, err := s.cowork.AnswerQuestion(ctx, c.org, c.user.GRN.String(), id, question, body.Button, chatQuery(body.Words))
	if err != nil {
		s.writeQuestionRefusal(w, r, c, stands, err)
		return
	}
	if forRun(r) != nil && s.ownAlone(r, c.user) {
		s.writeSaidTask(w, r, c, http.StatusOK, id, saidTask{})
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// WithdrawCoworkQuestion takes back a question the caller asked.
func (s *Server) WithdrawCoworkQuestion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, question apigen.QuestionId) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	stands, err := s.cowork.WithdrawQuestion(r.Context(), c.org, c.user.GRN.String(), id, question)
	if err != nil {
		s.writeQuestionRefusal(w, r, c, stands, err)
		return
	}
	if s.ownAlone(r, c.user) {
		s.writeSaidTask(w, r, c, http.StatusOK, id, saidTask{})
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// ListCoworkTaskMoves answers what happened to a task, the latest first.
func (s *Server) ListCoworkTaskMoves(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, params apigen.ListCoworkTaskMovesParams) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.TasksPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	moves, err := s.cowork.Moves(r.Context(), c.org, id, p.After.ID, p.Size+1)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkTaskMoveList{Moves: []apigen.CoworkTaskMove{}}
	moves, out.NextPageToken = listfilter.Cut(moves, p, func(m document.Moved) listfilter.Cursor { return listfilter.Cursor{ID: m.ID} })
	if moves, err = asGiven(s, r, moves, unkept); err != nil {
		writeError(w, err)
		return
	}
	var ids []string
	for _, m := range moves {
		ids = append(ids, m.By, m.To)
		if m.On != nil {
			ids = append(ids, m.On.Owner)
		}
	}
	v, err := s.viewer(r, c.user, ids)
	if err != nil {
		writeError(w, err)
		return
	}
	for _, m := range moves {
		out.Moves = append(out.Moves, v.move(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// stepping runs do with whom the page has to be shared with for the
// move: whoever an assign gives the task to, or an ask asks. A move
// whose own rule refuses it gives nobody the page.
func (s *Server) stepping(r *http.Request, c *caller, id string, step document.TaskStep, do func(document.Given) error) error {
	if step.Move != cowork.MoveAssign && step.Move != cowork.MoveAsk {
		return do(document.Given{})
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		return err
	}
	next, err := document.TaskOf(n).Apply(step.Move, c.user.GRN.String(), step.To)
	if err != nil {
		return err
	}
	if step.Move == cowork.MoveAssign {
		return s.giving(r, c, id, next.Assignee, do)
	}
	return s.sharing(r, c, id, next.Next, document.RoleView, do)
}

// MoveCoworkTask makes one move on a task.
func (s *Server) MoveCoworkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkTaskMoveDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	step := document.TaskStep{
		Move: cowork.Move(body.Move), Over: body.Over, To: chatQuery(body.To), Note: chatQuery(body.Note), Ask: questionFromAPI(body.Ask),
	}
	if c.user.Errand != nil && id != c.user.Errand.Page {
		writeError(w, document.ErrErrandPage)
		return
	}
	if c.user.Errand != nil && (!errandMoves[step.Move] || step.To != "" || step.Ask != nil) {
		writeError(w, identity.ErrInsufficientScope)
		return
	}
	ctx, raised := s.recording(r.Context())
	if err := s.stepping(r, c, id, step, func(given document.Given) error {
		step.Given = given
		return s.writes(r, c, id, func(to document.NodeStore, _ string) error {
			// The move is the assignee's to make, so the rules read them.
			// The store writes it as their bot's.
			return to.MoveTask(ctx, c.org, c.user.GRN.String(), id, step)
		})
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	if s.ownAlone(r, c.user) {
		x := saidTask{to: step.To, note: step.Note}
		if step.Move == cowork.MoveAssign {
			x.assignee = step.To
		}
		s.writeSaidTask(w, r, c, http.StatusOK, id, x)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// DeferCoworkTask puts a task off for the caller until a time.
func (s *Server) DeferCoworkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkTaskLater
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Until.IsZero() {
		writeError(w, document.ErrTaskLater)
		return
	}
	if err := s.cowork.DeferTask(r.Context(), c.org, c.user.GRN.String(), id, body.Until); err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// ResumeCoworkTask takes back putting a task off.
func (s *Server) ResumeCoworkTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.DeferTask(r.Context(), c.org, c.user.GRN.String(), id, time.Time{}); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
