package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/task"
)

// The reasons of a waiting start that whoever reads the task is told.
// Every other is for who asked alone, and none of them is answered.
const (
	startTurn     = "turn"
	startStarting = "starting"
	startLimit    = "limit"
)

// startsViewed answers how the starts of bots on tasks stand, by task.
func (s *Server) startsViewed(r *http.Request, c *caller, tasks []task.State) (map[string][]botrun.Start, error) {
	if s.runs == nil {
		return nil, nil
	}
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	starts, err := s.runs.Starts(r.Context(), c.org, ids)
	if err != nil {
		return nil, err
	}
	out := map[string][]botrun.Start{}
	for _, one := range starts {
		out[one.Task] = append(out[one.Task], one)
	}
	return out, nil
}

// startOf is the start of t as any reader of it is told, nil where
// nothing of it waits for a bot or is at work: a run that a bot is at
// before one that is starting, and that before what waits for the bot
// the task is with. A task a personal bot was picked for tells of that
// errand in its own words, and not here.
func startOf(t task.State, starts []botrun.Start) *apigen.BotStart {
	if t.Errand != nil {
		return nil
	}
	var running, starting, waiting *botrun.Start
	for i, one := range starts {
		switch {
		case one.Running:
			running = earlier(running, &starts[i])
		case one.Starting:
			starting = earlier(starting, &starts[i])
		case t.DoneAt == nil && one.Bot == t.Head.Assignee:
			waiting = &starts[i]
		}
	}
	switch {
	case running != nil:
		return &apigen.BotStart{State: apigen.BotStartRunning, Since: &running.Since}
	case starting != nil:
		return &apigen.BotStart{State: apigen.BotStartWaiting, Reason: optional(startStarting), Since: &starting.Since}
	case waiting == nil:
		return nil
	}
	out := &apigen.BotStart{State: apigen.BotStartWaiting, Since: &waiting.Since}
	switch {
	case !waiting.Until.IsZero():
		out.Reason, out.Until = optional(startLimit), &waiting.Until
	case waiting.Busy:
		out.Reason = optional(startTurn)
	}
	return out
}

// earlier is the one of a, which may be nil, and b that holds longer.
func earlier(a, b *botrun.Start) *botrun.Start {
	if a == nil || b.Since.Before(a.Since) {
		return b
	}
	return a
}
