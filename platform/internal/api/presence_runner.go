package api

import (
	"log/slog"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// maxRunnerBots is the most bots one request of a PC carries.
const maxRunnerBots = 1000

var errRunnerReport = errorx.New(errorx.KindInvalidArgument, "a report has a revision of 1 or more and at most 1000 bots")

// ReportMyRunner keeps what the bots of the caller's PC are doing
// (ADR-0395 decision 2). A bot the caller may not report for is named
// in the answer and the rest is kept.
func (s *Server) ReportMyRunner(w http.ResponseWriter, r *http.Request) {
	u, err := s.personalCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.presences == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "presence is not configured"))
		return
	}
	var body apigen.RunnerReport
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	bots, err := runnerBots(body)
	if err != nil {
		writeError(w, err)
		return
	}
	current, err := s.currentSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	kept, refused, err := s.mayReport(r, u, bots)
	if err != nil {
		writeError(w, err)
		return
	}
	report := presence.PCReport{
		Session: current.session.ID, Owner: u.GRN, Revision: body.Revision,
		Changed: len(bots) > 0, Bots: kept, All: body.All != nil && *body.All,
	}
	revision, err := s.presences.ReportPC(r.Context(), report, time.Now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	// A PC that sends its work names only as they change is heard here
	// too.
	if s.workNames != nil {
		// The report is kept already, so it is answered as kept.
		if err := s.workNames.Heard(r.Context(), current.session.ID, time.Now().UTC()); err != nil {
			slog.WarnContext(r.Context(), "a PC that told what its bots do was not marked heard for its work names",
				slog.String("error", err.Error()))
		}
	}
	waits := false
	if s.cowork != nil {
		if waits, err = s.cowork.ErrandWaits(r.Context(), u.GRN.String(), report.Runner()); err != nil {
			writeError(w, err)
			return
		}
	}
	var requests *bool
	if s.webhooks != nil {
		wait, err := s.webhooks.Store.Waits(r.Context(), u.GRN, report.Runner())
		if err != nil {
			writeError(w, err)
			return
		}
		requests = &wait
	}
	writeJSON(w, http.StatusOK, apigen.RunnerState{Revision: revision, Refused: refused, Errands: waits, Webhooks: requests})
}

// runnerBots reads the bots a report names, the last word of each.
func runnerBots(body apigen.RunnerReport) ([]presence.PCBot, error) {
	var changes []apigen.RunnerBot
	if body.Changes != nil {
		changes = *body.Changes
	}
	if body.Revision < 1 || len(changes) > maxRunnerBots {
		return nil, errRunnerReport
	}
	out := make([]presence.PCBot, 0, len(changes))
	at := make(map[grn.GRN]int, len(changes))
	for _, b := range changes {
		g, err := grn.Parse(b.Bot)
		if err != nil {
			return nil, errorx.Wrap(err, "bot", errorx.KindInvalidArgument)
		}
		doing, err := presence.ParseDoing(string(b.Status), b.Page)
		if err != nil {
			return nil, err
		}
		bot := presence.PCBot{Bot: g, Doing: doing}
		if g.ServiceType == registration.ServiceType && g.Organization != grn.RootOwner {
			bot.Org = grn.Org(g.Organization)
		}
		if i, seen := at[g]; seen {
			out[i] = bot
			continue
		}
		at[g] = len(out)
		out = append(out, bot)
	}
	return out, nil
}

// mayReport splits the bots into those u may report for and those
// refused: a personal bot is u's own, and on a registered one u is a
// member who holds iam:presence.report there and iam:bot.pc-host on it.
func (s *Server) mayReport(r *http.Request, u *user.User, bots []presence.PCBot) ([]presence.PCBot, []string, error) {
	may := map[grn.GRN]bool{}
	var personal []grn.GRN
	registered := map[grn.GRN][]grn.GRN{}
	for _, b := range bots {
		switch {
		case botrecord.IsPersonal(b.Bot):
			personal = append(personal, b.Bot)
		case !b.Org.IsZero():
			registered[b.Org] = append(registered[b.Org], b.Bot)
		}
	}
	if len(personal) > 0 {
		own, err := s.botRecords.ListPersonal(r.Context(), u.GRN)
		if err != nil {
			return nil, nil, err
		}
		for _, o := range own {
			may[o.GRN] = slices.Contains(personal, o.GRN)
		}
	}
	for o, theirs := range registered {
		hosted, err := s.hostedIn(r, u, o, theirs)
		if err != nil {
			return nil, nil, err
		}
		for _, g := range hosted {
			may[g] = true
		}
	}
	kept, refused := make([]presence.PCBot, 0, len(bots)), []string{}
	for _, b := range bots {
		if may[b.Bot] {
			kept = append(kept, b)
		} else {
			refused = append(refused, b.Bot.String())
		}
	}
	return kept, refused, nil
}

// hostedIn answers which of bots are active registered bots of o that u
// may run and report.
func (s *Server) hostedIn(r *http.Request, u *user.User, o grn.GRN, bots []grn.GRN) ([]grn.GRN, error) {
	c, err := s.callerIn(r, o, u)
	if errorx.IsKind(err, errorx.KindPermissionDenied) || errorx.IsKind(err, errorx.KindInvalidArgument) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if ok, err := s.allows(r, c, c.org, org.ActionPresenceReport); err != nil || !ok {
		return nil, err
	}
	active, err := s.presences.ActiveBots(r.Context(), c.org, bots)
	if err != nil {
		return nil, err
	}
	return visible(s, r, c, org.ActionBotPcHost, active, func(g grn.GRN) grn.GRN { return g })
}
