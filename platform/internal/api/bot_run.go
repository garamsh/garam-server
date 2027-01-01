package api

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
)

// maxRunRows is how many rows one run is asked for, as the contract says.
const maxRunRows = 100

// The refusals of a run's routes beside [botrun]'s own.
var (
	// errRunOver is a run that ended, to its own desktop, which asks how
	// the run stands and presents no token of it.
	errRunOver   = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: "bot.run_over"}, "the bot's run is over")
	errRunOf     = errorx.New(errorx.KindInvalidArgument, "a run is for exactly one of owner, rows, after and splitFrom")
	errByPerson  = errorx.New(errorx.KindInvalidArgument, "byPerson is of owner alone")
	errNoBotRuns = errorx.New(errorx.KindUnavailable, "the runs of bots are not configured")
	errRunEnd    = errorx.New(errorx.KindInvalidArgument, "how is done, failed, stopped, cut_off, not_begun or not_chosen")
)

// WithBotRuns gives the server the runs of the bots of organizations,
// without which it takes no registered bot's own credential: that names
// no run, and is refused once the bot's owner began one but at the routes
// of [betweenRuns] (ADR-0475 decision 3).
func (s *Server) WithBotRuns(runs botrun.Holder) *Server {
	s.runs = runs
	return s
}

// WithDeskWork gives the server the start of a registered bot on what
// was given to it. Without it no run is begun of rows.
func (s *Server) WithDeskWork(desk *givenwork.Desk) *Server {
	s.desk = desk
	return s
}

// ownBot is a registered bot the request's session is the owner of, and
// that session.
type ownBot struct {
	bot     *registration.Bot
	caller  *caller
	session string
}

// ownBotOf reads the bot the path names, by a person's session alone.
// One that is not the caller's own is not found.
func (s *Server) ownBotOf(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) (ownBot, error) {
	if s.runs == nil || s.registrations == nil || s.orgs == nil || s.botRecords == nil {
		return ownBot{}, errNoBotRuns
	}
	current, err := s.currentSession(r)
	if err != nil {
		return ownBot{}, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), current.user)
	if err != nil {
		return ownBot{}, err
	}
	b, err := s.registrationOf(r.Context(), c, slug)
	if err != nil {
		return ownBot{}, err
	}
	if b.Owner != current.user.GRN {
		return ownBot{}, registration.ErrBotNotFound
	}
	return ownBot{bot: b, caller: c, session: current.session.ID}, nil
}

// workingBotOf is ownBotOf for a bot that a token would be issued for
// now: registered still, and switched on.
func (s *Server) workingBotOf(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) (ownBot, error) {
	own, err := s.ownBotOf(r, orgSlug, slug)
	if err != nil {
		return ownBot{}, err
	}
	_, err = identity.NewStanding(s.registrations, s.orgs, s.botRecords).RegisteredOwner(r.Context(), own.bot.GRN)
	if errors.Is(err, identity.ErrNotDelegable) {
		return ownBot{}, registration.ErrNotActive
	}
	return own, err
}

// one reports whether exactly one of of is true.
func one(of ...bool) bool {
	n := 0
	for _, is := range of {
		if is {
			n++
		}
	}
	return n == 1
}

// BeginBotRun makes a run of the caller's own bot, or answers the one
// the same request made (ADR-0475 decision 2).
func (s *Server) BeginBotRun(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	own, err := s.workingBotOf(r, orgSlug, slug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotRunBeginning
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	b := botrun.Beginning{
		Org: own.bot.Organization, Bot: own.bot.GRN, Owner: own.bot.Owner, Session: own.session,
		Request: body.Id.String(), Outside: body.Outside != nil && *body.Outside, ByPerson: body.ByPerson != nil && *body.ByPerson,
	}
	owner := body.Owner != nil && *body.Owner
	switch {
	case body.Id == uuid.Nil:
		err = errorx.New(errorx.KindInvalidArgument, "id is a UUID the caller drew")
	case body.ByPerson != nil && !owner:
		err = errByPerson
	case one(owner, body.Rows != nil, body.After != nil, body.SplitFrom != nil) && owner:
	case one(owner, body.Rows != nil, body.After != nil, body.SplitFrom != nil) && body.After != nil:
		b.After = body.After.String()
	case one(owner, body.Rows != nil, body.After != nil, body.SplitFrom != nil) && body.SplitFrom != nil:
		b.SplitFrom = body.SplitFrom.String()
	case one(owner, body.Rows != nil, body.After != nil, body.SplitFrom != nil):
		if b.Rows = *body.Rows; len(b.Rows) == 0 || len(b.Rows) > maxRunRows {
			err = errRunOf
		}
	default:
		err = errRunOf
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var run botrun.Standing
	switch {
	case owner || b.After != "" && s.desk == nil:
		run, err = s.runs.Begin(r.Context(), b)
	case s.desk == nil || s.decisions == nil || s.cowork == nil || s.tasks == nil:
		err = errNoBotRuns
	default:
		run, err = s.desk.Begin(r.Context(), b, givenwork.MayGive(s.decisions), givenwork.MayStill(s.decisions))
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var askers *[]apigen.TaskPerson
	if run.Askers != nil {
		v, err := s.taskViewing(r, own.caller, run.Askers)
		if err != nil {
			writeError(w, err)
			return
		}
		people := v.people(run.Askers)
		askers = &people
	}
	writeRunHeld(w, run, askers)
}

// RenewBotRun says that a run of the caller's own bot goes on, and
// answers whether it is to (ADR-0475 decision 2). Of a bot switched off
// it answers no run, which the desktop reads as the end of it.
func (s *Server) RenewBotRun(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.BotRunID) {
	own, err := s.workingBotOf(r, orgSlug, slug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotRunRenewal
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	run, err := s.runs.Renew(r.Context(), id.String(), own.bot.GRN, own.session, body.Outside != nil && *body.Outside)
	if errors.Is(err, botrun.ErrOver) {
		err = errRunOver
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeRunHeld(w, run, nil)
}

// EndBotRun says that a run of the caller's own bot ended. A bot
// switched off or whose registration ended has its runs ended too.
func (s *Server) EndBotRun(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.BotRunID) {
	own, err := s.ownBotOf(r, orgSlug, slug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotRunEnding
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	switch body.How {
	case apigen.BotRunEndedDone, apigen.BotRunEndedFailed, apigen.BotRunEndedStopped, apigen.BotRunEndedCutOff,
		apigen.BotRunEndedNotBegun, apigen.BotRunEndedNotChosen:
	default:
		writeError(w, errRunEnd)
		return
	}
	if err := s.runs.End(r.Context(), id.String(), own.bot.GRN, own.session, botrun.Ending(body.How)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeRunHeld(w http.ResponseWriter, run botrun.Standing, askers *[]apigen.TaskPerson) {
	id, err := uuid.Parse(run.ID)
	if err != nil {
		writeError(w, errorx.Wrap(err, "a run's ID", errorx.KindInternal))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	out := apigen.BotRunHeld{
		Run: id, Kind: apigen.BotRunKind(run.Kind), Outside: run.Outside, Stop: run.Stopping, Askers: askers,
		Conversation: optional(run.Conversation),
	}
	if len(run.Rows) > 0 {
		out.Rows = &run.Rows
	}
	writeJSON(w, http.StatusOK, out)
}

// ForgetRegisteredBotRuns has the caller's own bot be one whose owner
// never began a run of it, for an earlier desktop put back (ADR-0475
// decision 3).
func (s *Server) ForgetRegisteredBotRuns(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	own, err := s.ownBotOf(r, orgSlug, slug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.runs.ForgetBot(r.Context(), orgGRN(orgSlug), own.bot.GRN, own.bot.Owner); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
