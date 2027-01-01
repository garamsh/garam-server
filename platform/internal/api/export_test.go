package api

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// DeclareActions stands actions in for what the manifests declare, so
// a test reaches an app's requested actions before a manifest declares
// one an installation may be granted (ADR-0192 decision 6).
func (s *Server) DeclareActions(actions []grn.ActionInfo) { s.apps.declared = actions }

// SetLiveKeepAlive sets how often a live stream asks again whether its
// reader may still read the page, and answers the interval it replaces.
func SetLiveKeepAlive(d time.Duration) time.Duration {
	prev := liveKeepAlive
	liveKeepAlive = d
	return prev
}

// SetLiveAnswerHeld sets how long a live stream and a cursor's sender go
// on one answer, for a server given its live state after, and answers the
// span it replaces.
func SetLiveAnswerHeld(d time.Duration) time.Duration {
	prev := liveAnswerHeld
	liveAnswerHeld = d
	return prev
}

// PartiesOf is who a question about u is asked of.
func PartiesOf(u *user.User) policydecision.Question { return partiesOf(u) }

// CallerIn is whether u is admitted to org at all.
func (s *Server) CallerIn(r *http.Request, org grn.GRN, u *user.User) error {
	_, err := s.callerIn(r, org, u)
	return err
}

// AuthorizedCaller is whether u may do action on target, which is not a
// page.
func (s *Server) AuthorizedCaller(r *http.Request, org, target grn.GRN, u *user.User, action string) error {
	_, err := s.authorizedCaller(r, org, target, u, action)
	return err
}

// HoldPresenceStream takes one of who's streams of org.
func (s *Server) HoldPresenceStream(who, org grn.GRN) (func(), bool) {
	return s.presenceStream.streams.hold(who, org)
}

// SetOrgReadWithin sets the time one organization of a list has to
// answer in.
func (s *Server) SetOrgReadWithin(d time.Duration) { s.orgReadWithin = d }

// SetOrgReadsAtOnce sets how many parts of lists the server reads at
// once, as Config.OrgReadsAtOnce does.
func (s *Server) SetOrgReadsAtOnce(n int) { s.orgReads = make(chan struct{}, n) }

// PlacesToken is the next-page token of a list of every organization
// whose parts ended at in.
func PlacesToken(in map[string]listfilter.Cursor) string {
	out := newPlaces()
	out.apart(context.Background(), slices.Sorted(maps.Keys(in)))
	for part, c := range in {
		out.set(part, c)
	}
	return out.token()
}

// PlaceIn answers where part ended in token, for a reader whose parts
// are among.
func PlaceIn(t testing.TB, token, part string, among ...string) listfilter.Cursor {
	t.Helper()
	at, err := placesOf(&token)
	if err != nil {
		t.Fatal(err)
	}
	at.apart(context.Background(), among)
	return at.after(part)
}

// SetLiveRecheck sets how often a node's live stream asks whether its
// reader may still read it, and returns what it was.
func SetLiveRecheck(d time.Duration) time.Duration {
	prev := liveRecheck
	liveRecheck = d
	return prev
}

// BotOperations names the operations of the table of what a run is given,
// for its test.
func BotOperations() []string {
	out := make([]string, 0, len(botOperations))
	for route := range botOperations {
		out = append(out, route)
	}
	return out
}

// HeldOperations says of each operation whether it is kept from a run
// others asked in as the bot's own, and whether the policy service keeps it.
func HeldOperations() (all, own, policy []string) {
	for route, by := range heldOperations {
		all = append(all, route)
		switch by {
		case heldByOwner:
			own = append(own, route)
		case heldByPolicy:
			policy = append(policy, route)
		case heldByTask, heldByNothing:
		}
	}
	return all, own, policy
}

// RowOperations names those of the table that say themselves which of what
// they answer is marked.
func RowOperations() []string {
	var out []string
	for route, does := range botOperations {
		if does == givesRows {
			out = append(out, route)
		}
	}
	return out
}

// IsOldTaskPath reports whether every operation of path is one of before
// the move of tasks.
func IsOldTaskPath(path string) bool { return oldTaskPaths[path] }

// HeldPerThing are the actions a permit cannot be told to give on
// everything inside an entity.
var HeldPerThing = heldPerThing

// AuthorizePlace is what giving a place in a team or project asks of u.
func (s *Server) AuthorizePlace(r *http.Request, orgGRN grn.GRN, u *user.User, place grn.GRN) error {
	return s.authorizePlace(r, orgGRN, u, place)
}
