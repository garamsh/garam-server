package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	rules "github.com/garamsh/garam/lib/task"
)

// askTaskOwner asks the owner what a run of a task's errand asks. A
// page is asked for by no run of a task yet.
func (s *Server) askTaskOwner(w http.ResponseWriter, r *http.Request, c *caller, q document.ErrandQuestion) {
	asked := task.ErrandQuestion{Kind: task.ErrandAsk(q.Kind), Asks: taskQuestionOf(q.Asks), HandedBack: (*task.ErrandHandBack)(q.HandedBack)}
	if asked.Kind != task.ErrandAsksQuestion && asked.Kind != task.ErrandHandedBack {
		writeError(w, document.ErrErrandAsk)
		return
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

// taskQuestionOf is q as a task keeps one.
func taskQuestionOf(q cowork.Question) rules.Question {
	out := rules.Question{Text: q.Text}
	for _, b := range q.Buttons {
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
