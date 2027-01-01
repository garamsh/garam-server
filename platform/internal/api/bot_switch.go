package api

import (
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var (
	errNoSwitches     = errorx.New(errorx.KindUnavailable, "the switches of given work are not configured")
	errSwitchByPerson = errorx.New(errorx.KindPermissionDenied, "only a person switches what a bot starts by itself")
	errOneOfBotWork   = errorx.New(errorx.KindInvalidArgument, "a change is one of startsItself and giving")
	errNoStopped      = errorx.New(errorx.KindInvalidArgument, "stopped is true or false")
	errBySubscription = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.subscription"},
		"a bot on a subscription is turned on by who signed in with it alone")
)

// WithBotSwitches gives the server the switches over what clusters'
// bots start by themselves (ADR-0475 decision 11).
func (s *Server) WithBotSwitches(switches botswitch.Store) *Server {
	s.switches = switches
	return s
}

// clusterBot is a declared bot of an organization, as a caller reads
// it.
type clusterBot struct {
	grn grn.GRN
	// subscription is that it reaches its model by a person's
	// subscription. garam is not told whose.
	subscription bool
}

// clusterBotOf reads the bot, which is not found where no cluster of
// the organization runs it: a bot of a member's PC is switched there.
func (s *Server) clusterBotOf(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (clusterBot, error) {
	if s.switches == nil || s.apps == nil || s.apps.declarations == nil {
		return clusterBot{}, errNoSwitches
	}
	out := clusterBot{grn: botGRN(orgSlug, botSlug)}
	place, err := s.apps.declarations.PlaceOfDeclaredBot(r.Context(), orgGRN(orgSlug), out.grn)
	if err != nil {
		return clusterBot{}, err
	}
	d, err := s.apps.declarations.GetDeclaration(r.Context(), place, botSlug)
	if err != nil {
		return clusterBot{}, err
	}
	out.subscription = bot.OnSubscription(d.Object.JSON())
	return out, nil
}

// GetBotWork answers whether given work starts a cluster's bot.
// Requires iam:bot.read on the bot.
func (s *Server) GetBotWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	u, err := s.currentUser(r)
	if err == nil && !u.InPerson() {
		err = errSwitchByPerson
	}
	if err != nil {
		writeError(w, err)
		return
	}
	o := orgGRN(orgSlug)
	c, err := s.authorizedCaller(r, o, botGRN(orgSlug, botSlug), u, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.clusterBotOf(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBotWork(w, r, c, b)
}

// UpdateBotWork turns given work of a cluster's bot on or off. Requires
// iam:bot.configure on the bot, and a person's session.
func (s *Server) UpdateBotWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	u, err := s.byHand(r, errSwitchByPerson)
	if err != nil {
		writeError(w, err)
		return
	}
	o := orgGRN(orgSlug)
	c, err := s.authorizedCaller(r, o, botGRN(orgSlug, botSlug), u, org.ActionBotConfigure)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.clusterBotOf(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotWorkChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	switch {
	case (body.StartsItself == nil) == (body.Giving == nil):
		err = errOneOfBotWork
	case body.Giving != nil:
		err = s.chooseGivers(r, c, b.grn, givingChange{
			who: string(body.Giving.Who), revision: body.Giving.Revision,
			people: listed(body.Giving.People), teams: listed(body.Giving.Teams),
		})
	case *body.StartsItself && b.subscription:
		err = errBySubscription
	default:
		err = s.switches.SetBot(r.Context(), o, b.grn, *body.StartsItself, u.GRN)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBotWork(w, r, c, b)
}

// writeBotWork answers how the bot stands to c.
func (s *Server) writeBotWork(w http.ResponseWriter, r *http.Request, c *caller, b clusterBot) {
	own, err := s.switches.Bot(r.Context(), c.org, b.grn)
	if err != nil {
		writeError(w, err)
		return
	}
	of, err := s.switches.Org(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	running, err := s.switches.Running(r.Context(), c.org, b.grn)
	if err != nil {
		writeError(w, err)
		return
	}
	// What the caller may do is no refusal of theirs to record.
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	mayConfigure, err := s.allows(probe, c, b.grn, org.ActionBotConfigure)
	if err != nil {
		writeError(w, err)
		return
	}
	mayGive, err := s.allows(probe, c, b.grn, org.ActionBotChat)
	if err != nil {
		writeError(w, err)
		return
	}
	// A bot on a subscription is off: garam does not know who signed in.
	starts := own.On && !b.subscription
	out := apigen.BotWork{
		StartsItself: starts,
		Running:      running,
		MayTurn:      mayConfigure && !b.subscription,
		MayGive:      mayGive,
	}
	out.ChangedAt, out.ChangedBy = changed(own)
	if b.subscription {
		out.Subscription = &struct {
			Person *apigen.TaskPerson `json:"person,omitempty"`
		}{}
	}
	if !of.On {
		stopped := true
		out.OrgStopped = &stopped
	}
	if out.Giving, err = s.giversAnswered(probe, c, b.grn); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// GetOrgBotWork answers whether the organization stopped what its
// clusters' bots start by themselves. Requires the member role.
func (s *Server) GetOrgBotWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err == nil && !u.InPerson() {
		err = errSwitchByPerson
	}
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err == nil && s.switches == nil {
		err = errNoSwitches
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeOrgBotWork(w, r, c)
}

// UpdateOrgBotWork stops what the organization's clusters' bots start
// by themselves, or lets it go on. Requires iam:org.edit, and a
// person's session.
func (s *Server) UpdateOrgBotWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.byHand(r, errSwitchByPerson)
	if err != nil {
		writeError(w, err)
		return
	}
	o := orgGRN(orgSlug)
	c, err := s.authorizedCaller(r, o, o, u, org.ActionOrgEdit)
	if err == nil && s.switches == nil {
		err = errNoSwitches
	}
	if err != nil {
		writeError(w, err)
		return
	}
	// The generated type reads a body with no `stopped` as false, which
	// would lift a stop.
	var body struct {
		Stopped *bool `json:"stopped"`
	}
	err = decodeJSON(r, &body)
	if err == nil && body.Stopped == nil {
		err = errNoStopped
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.switches.SetOrg(r.Context(), o, !*body.Stopped, u.GRN); err != nil {
		writeError(w, err)
		return
	}
	s.writeOrgBotWork(w, r, c)
}

func (s *Server) writeOrgBotWork(w http.ResponseWriter, r *http.Request, c *caller) {
	of, err := s.switches.Org(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	running, err := s.switches.Running(r.Context(), c.org, grn.GRN{})
	if err != nil {
		writeError(w, err)
		return
	}
	may, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionOrgEdit)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.OrgBotWork{Stopped: !of.On, Running: running, MayChange: may}
	out.ChangedAt, out.ChangedBy = changed(of)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// changed is when a switch was changed and by whom, both absent where
// nobody did.
func changed(s botswitch.Setting) (*time.Time, *apigen.TaskPerson) {
	if s.ChangedAt.IsZero() {
		return nil, nil
	}
	var by *apigen.TaskPerson
	if !s.ChangedBy.IsZero() {
		by = &apigen.TaskPerson{Id: s.ChangedBy.String(), Name: s.ChangedByName}
	}
	return &s.ChangedAt, by
}
