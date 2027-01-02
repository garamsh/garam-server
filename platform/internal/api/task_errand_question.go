package api

import (
	"log/slog"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// askTaskOwner asks the owner what a run of a task's errand asks.
func (s *Server) askTaskOwner(w http.ResponseWriter, r *http.Request, c *caller, q document.ErrandQuestion) {
	asked := task.ErrandQuestion{
		Kind: task.ErrandAsk(q.Kind), Asks: taskQuestionOf(q), HandedBack: (*task.ErrandHandBack)(q.HandedBack),
		Skill: q.Skill, Length: q.Length,
	}
	if asked.Asks.Context != "" {
		if err := asked.Asks.Check(); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.mayOnTaskErrand(r, c, org.ActionTaskWrite); err != nil {
		writeError(w, err)
		return
	}
	if err := s.admitBot(r.Context(), c); err != nil {
		writeError(w, err)
		return
	}
	by, err := s.taskActor(r, c)
	if err == nil {
		err = s.holdToReads(r, c, by)
	}
	if err == nil && q.Kind == document.ErrandAsksRead {
		var about task.ErrandPage
		about, asked.Many, err = s.askedToRead(r, c, q.Pages[0].Page)
		asked.Pages = []task.ErrandPage{about}
	}
	if err == nil {
		var e task.OwnErrand
		if e, err = s.tasks.OwnErrand(r.Context(), by.ID, by.Under.ID); err == nil {
			err = s.tasks.AskOwner(r.Context(), e, *by.Under, asked)
		}
	}
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// askedToRead is the page a run asks to read and who of the task's
// readers would come to read what it copies from there. many is that it
// is not known, and the owner is given no button to let it. That the
// page is not there, or not its owner's to read, is told to the owner
// alone: an error here would tell the bot.
func (s *Server) askedToRead(r *http.Request, c *caller, page string) (about task.ErrandPage, many bool, err error) {
	about.Page = page
	if s.cowork == nil {
		return about, true, nil
	}
	g, err := documentGRN(c.org, page)
	if err != nil {
		return about, true, nil
	}
	reads, err := s.reads(r.Context(), c.user.GRN, g)
	if err != nil || !reads {
		return about, true, err
	}
	reading, people, err := s.taskReading(r, c)
	if err != nil {
		return about, true, err
	}
	covered, err := s.coveredFor(r, c.org, "", people, []string{page}, false)
	if err != nil {
		slog.WarnContext(r.Context(), "who would read a page an errand asks for is not known",
			slog.String("errand", c.user.Errand.ID), slog.String("error", err.Error()))
		return about, true, nil
	}
	of, counted, err := s.cowork.CountTaskReaders(r.Context(), reading, page, covered)
	if err != nil || !counted {
		return about, true, err
	}
	bound := document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: []document.ErrandPage{of}}.Bound()
	return task.ErrandPage(bound.Pages[0]), bound.Many, nil
}

// taskQuestionOf is what q asks as a task keeps it.
func taskQuestionOf(q document.ErrandQuestion) rules.Question {
	out := rules.Question{Text: q.Asks.Text, Context: q.Context}
	for _, b := range q.Asks.Buttons {
		out.Buttons = append(out.Buttons, rules.Button{Label: b.Label, Kind: rules.ButtonKind(b.Kind), Note: b.Note})
	}
	return out
}

// answerTaskErrand keeps the owner's answer to what the bot on a task
// asked, and answers the task.
func (s *Server) answerTaskErrand(w http.ResponseWriter, r *http.Request, e task.OwnErrand, question, session string) {
	var body apigen.ErrandAnswerDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if e.State == rules.ErrandOver {
		writeError(w, document.ErrErrandOver)
		return
	}
	c, err := s.taskErrandOwner(r, e)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := errandAnswerOf(body)
	var may []task.ErrandPage
	if err == nil && string(a.Press) == task.ErrandLet {
		may, err = s.mayLetTask(r, c, e, question)
	}
	if err == nil {
		answer := task.ErrandAnswer{Press: string(a.Press), Button: a.Button, Words: a.Words}
		err = s.tasks.AnswerOwner(r.Context(), e, question, session, answer, s.letTaskPages(e, may))
	}
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	t, err := s.tasks.Read(r.Context(), c.org, c.user.GRN.String(), e.Task)
	s.writeTaskState(w, r, c, http.StatusOK, taskAny, t, err)
}
