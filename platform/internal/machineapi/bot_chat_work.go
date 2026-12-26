package machineapi

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"time"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithChatWorks gives the server the works of the chat turns (ADR-0418)
// and where its held requests are woken. A server without the works
// answers their routes unavailable, and one without wakes answers a held
// request only once its wait ends.
func (s *Server) WithChatWorks(works chat.Works, wakes *chat.TurnWakes) *Server {
	s.works, s.turnWakes = works, wakes
	return s
}

// The bounds and forms of a report in the contract.
const reportSteps = 200

var (
	stepID   = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._:|-]{0,127}$`)
	stepKind = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,31}$`)
)

// errReportBody is a report past the bound on a request's body.
var errReportBody = errorx.New(errorx.KindInvalidArgument, "the report is larger than 1 MiB")

// errReportUnread is a report that is not one the contract describes.
var errReportUnread = errorx.New(errorx.KindInvalidArgument, "the report could not be read")

// The times a moved time is held between: a year outside them has no
// form in an answer.
var (
	firstTime = time.Unix(0, 0).UTC()
	lastTime  = time.Date(9999, time.December, 1, 0, 0, 0, 0, time.UTC)
)

// ReportBotChatWork keeps what a bot's process tells of the work of a
// chat turn it was handed, and answers the turn's state (ADR-0418
// decision 3). It authenticates as PollBotChat does, on a bound of its
// own.
func (s *Server) ReportBotChatWork(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, turn string) {
	bot, ok := s.workCaller(w, r, botGRN)
	if !ok {
		return
	}
	var submitted machinegen.BotChatWorkReport
	if err := json.NewDecoder(r.Body).Decode(&submitted); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErrorStatus(w, http.StatusRequestEntityTooLarge, errReportBody)
			return
		}
		// A decoder's error quotes the value it could not read, which
		// would reach the request log: a report's words never do.
		writeError(w, errReportUnread)
		return
	}
	report, err := workReport(submitted, time.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	state, err := s.works.ReportWork(r.Context(), bot, turn, report)
	if err != nil {
		writeError(w, err)
		return
	}
	writeTurnState(w, state)
}

// WatchBotChatTurn holds a process's request for the turn it runs until
// the turn is watched other than it last heard, is to be stopped or is
// gone, or its wait ends (ADR-0418 decision 4).
func (s *Server) WatchBotChatTurn(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, turn string, params machinegen.WatchBotChatTurnParams) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return
	}
	done, err := s.bots.HoldChatWatch(caller.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	defer done()
	bot, ok := s.workBot(w, caller.Bot, botGRN)
	if !ok {
		return
	}
	heard := params.Watched != nil && *params.Watched
	state, err := chat.WatchTurn(r.Context(), s.works, s.turnWakes, bot, turn, params.ClaimId, heard, chat.WatchWait)
	if err != nil {
		writeError(w, err)
		return
	}
	writeTurnState(w, state)
}

// workCaller admits a bot's report of a turn's work against its bound,
// and answers the bot, or writes the refusal itself.
func (s *Server) workCaller(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn) (grn.GRN, bool) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return grn.GRN{}, false
	}
	if err := s.bots.AdmitChatReport(caller.Bot); err != nil {
		writeError(w, err)
		return grn.GRN{}, false
	}
	return s.workBot(w, caller.Bot, botGRN)
}

// workBot is chatBot for a route of a turn's work.
func (s *Server) workBot(w http.ResponseWriter, caller grn.GRN, botGRN machinegen.BotGrn) (grn.GRN, bool) {
	bot, ok := s.chatBot(w, caller, botGRN)
	if ok && s.works == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "no work is kept on this listener"))
		return grn.GRN{}, false
	}
	return bot, ok
}

func writeTurnState(w http.ResponseWriter, state chat.TurnState) {
	writeJSON(w, http.StatusOK, machinegen.BotChatTurnState{Watched: state.Watched, Stop: state.Stop, Gone: state.Gone})
}

// workReport is the report submitted asks for, its times moved from the
// process's clock onto garam's by what stands between sentAt and now.
// Sizes are cut where the work is kept and refused nowhere.
func workReport(submitted machinegen.BotChatWorkReport, now time.Time) (chat.WorkReport, error) {
	invalid := func(what string) (chat.WorkReport, error) {
		return chat.WorkReport{}, errorx.New(errorx.KindInvalidArgument, what)
	}
	if submitted.ClaimId == "" {
		return invalid("claim_id is required")
	}
	if submitted.SentAt.IsZero() {
		return invalid("sentAt is required")
	}
	ahead := now.Sub(submitted.SentAt)
	ours := func(t time.Time) time.Time {
		moved := t.Add(ahead)
		switch {
		case moved.Before(firstTime):
			return firstTime
		case moved.After(lastTime):
			return lastTime
		}
		return moved
	}
	out := chat.WorkReport{Claim: submitted.ClaimId, Name: submitted.Name, Failed: submitted.Failed}
	if submitted.NewsAt != nil {
		at := ours(*submitted.NewsAt)
		out.NewsAt = &at
	}
	if p := submitted.Progress; p != nil {
		if p.Done < 0 || p.Count < 1 {
			return invalid("progress is done of at least 0 and count of at least 1")
		}
		out.Progress = &chat.Progress{Done: min(p.Done, math.MaxInt32), Count: min(p.Count, math.MaxInt32)}
	}
	if submitted.Steps == nil {
		return out, nil
	}
	if len(*submitted.Steps) > reportSteps {
		return invalid("a report holds at most 200 steps")
	}
	for _, step := range *submitted.Steps {
		if !stepID.MatchString(step.Id) || (step.Parent != nil && !stepID.MatchString(*step.Parent)) {
			return invalid("not a step's id")
		}
		if step.Kind != nil && !stepKind.MatchString(*step.Kind) {
			return invalid("not a step's kind")
		}
		if !step.State.Valid() {
			return invalid("not a step's state")
		}
		if step.StartedAt.IsZero() {
			return invalid("a step's startedAt is required")
		}
		s := chat.Step{
			ID: step.Id, Parent: deref(step.Parent), State: chat.StepState(step.State),
			StartedAt: ours(step.StartedAt), Output: step.Output,
			Withheld: step.OutputWithheld != nil && *step.OutputWithheld,
			Words: chat.StepWords{
				Kind: deref(step.Kind), Server: step.Server != nil && *step.Server, Name: deref(step.Name),
				Tool: deref(step.Tool), Label: deref(step.Label), Title: deref(step.Title),
				Subject: deref(step.Subject), Command: deref(step.Command),
			},
		}
		if step.EndedAt != nil {
			at := ours(*step.EndedAt)
			s.EndedAt = &at
		}
		if c := step.OutputCut; c != nil {
			if c.At < 0 || c.Bytes < 0 {
				return invalid("an output's cut is at and of at least 0 bytes")
			}
			s.Cut = &chat.OutputCut{At: min(c.At, math.MaxInt32), Bytes: c.Bytes}
		}
		if step.ExitCode != nil {
			code := max(min(*step.ExitCode, math.MaxInt32), math.MinInt32)
			s.ExitCode = &code
		}
		out.Steps = append(out.Steps, s)
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
