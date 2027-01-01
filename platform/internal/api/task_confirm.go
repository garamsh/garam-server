package api

import (
	"context"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ConfirmTask keeps that the caller confirmed the task as they read it,
// who is then who asked for it (garam ADR-0481 decision 8). It is a
// person's alone: a bot that confirmed its own work would ask for it.
func (s *Server) ConfirmTask(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	if _, err := s.currentSession(r); err != nil {
		writeError(w, err)
		return
	}
	c, by, err := s.taskWrite(r, orgSlug, org.ActionTaskWrite)
	if err == nil && (by.Bot || delegatedPresented(r)) {
		err = errorx.New(errorx.KindPermissionDenied, "a task is confirmed by a person's session alone")
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskConfirmation
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Version < 1 {
		writeError(w, errTaskVersion)
		return
	}
	var t task.State
	t, err = s.tasks.Confirm(r.Context(), c.org, by, id, int64(body.Version),
		func(ctx context.Context, bot string) (bool, error) {
			target, err := grn.Parse(bot)
			if err != nil {
				return false, errorx.Wrap(err, "stored bot", errorx.KindInternal)
			}
			return s.allows(r.WithContext(policydecision.AsProbe(ctx)), c, target, org.ActionBotChat)
		})
	s.writeTaskState(w, r, c, http.StatusOK, taskAny, t, err)
}
