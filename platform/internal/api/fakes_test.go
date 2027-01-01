package api_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam-server/platform/internal/watch"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// fakeProvider proves the provider abstraction: a second provider is a
// value satisfying authn.Provider, and call sites never change.
type fakeProvider struct {
	name     string
	identity *authn.Identity
	err      error
}

func (p *fakeProvider) Name() string { return p.name }

func (p *fakeProvider) AuthCodeURL(state, verifier string) string {
	return "https://idp.example/auth?state=" + state
}

func (p *fakeProvider) Exchange(_ context.Context, _, _ string) (*authn.Identity, error) {
	return p.identity, p.err
}

// fakeUserStore is an in-memory user.Store double. Unimplemented
// methods panic via the embedded interface; tests only touch what is
// implemented.
type fakeUserStore struct {
	user.Store
	mu   sync.Mutex
	byID map[string]*user.User
}

func newFakeUserStore() *fakeUserStore {
	return &fakeUserStore{byID: map[string]*user.User{}}
}

// Create records a user. A second row under one GRN is refused the way
// the postgres store refuses it — the driver's own error through
// pgxerr.Classify (internal/user/postgres/postgres.go) — because a
// double this surface reads its own answers from must carry what
// production carries, text included.
func (s *fakeUserStore) Create(_ context.Context, u *user.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, held := s.byID[u.GRN.String()]; held {
		return pgxerr.Classify(&pgconn.PgError{
			Severity:       "ERROR",
			Code:           "23505",
			Message:        `duplicate key value violates unique constraint "users_pkey"`,
			ConstraintName: "users_pkey",
			TableName:      "users",
		}, "create", nil, nil)
	}
	s.byID[u.GRN.String()] = u
	return nil
}

func (s *fakeUserStore) Get(_ context.Context, g grn.GRN) (*user.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.byID[g.String()]
	if !ok {
		return nil, user.ErrUserNotFound
	}
	return u, nil
}

func (s *fakeUserStore) Update(_ context.Context, g grn.GRN, p user.Patch) (*user.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.byID[g.String()]
	if !ok {
		return nil, user.ErrUserNotFound
	}
	if p.Nickname != nil {
		u.Nickname = *p.Nickname
	}
	if p.Preferences != nil {
		u.Preferences = p.Preferences.Apply(u.Preferences)
	}
	return u, nil
}

func (s *fakeUserStore) ListByGRNs(_ context.Context, grns []grn.GRN) ([]*user.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	users := make([]*user.User, 0, len(grns))
	for _, g := range grns {
		if u, ok := s.byID[g.String()]; ok {
			users = append(users, u)
		}
	}
	return users, nil
}

// remove drops a user row, leaving memberships that name it
// unresolvable.
func (s *fakeUserStore) remove(g grn.GRN) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, g.String())
}

// Delete removes a user, as a registration that could not finish
// does with the one it created.
func (s *fakeUserStore) Delete(_ context.Context, g grn.GRN) error {
	s.remove(g)
	return nil
}

// fakeSessionStore is an in-memory authn.SessionStore double. That a
// sign-out ends the sessions web clients opened from it is the
// Postgres store's, which the integration tests exercise.
type fakeSessionStore struct {
	mu   sync.Mutex
	byID map[string]*authn.Session
	// closing says whose account is being deleted, and nil that nobody's is.
	closing func(grn.GRN) bool
	// closingReads counts what GetClosing was asked.
	closingReads int
	// deleteErr is what Delete answers where it is set.
	deleteErr error
}

func newFakeSessionStore() *fakeSessionStore {
	return &fakeSessionStore{byID: map[string]*authn.Session{}}
}

func (s *fakeSessionStore) Create(_ context.Context, token string, sess *authn.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess.ID == "" {
		// The database names every session it stores.
		sess.ID = uuid.NewString()
	}
	if sess.SignIn == "" {
		sess.SignIn = sess.ID
	}
	s.byID[token] = sess
	return nil
}

// CreateDevice holds the device session by its access token.
func (s *fakeSessionStore) CreateDevice(ctx context.Context, user grn.GRN, d authn.DeviceOpening) error {
	return s.Create(ctx, d.Tokens.Access, &authn.Session{User: user, Kind: authn.SessionCLI, Key: d.Key, Name: d.Client, SignedInBy: d.SignedInBy,
		SignedInAt: time.Now(),
		CreatedAt:  time.Now(), ExpiresAt: d.Tokens.AccessExpiresAt})
}

// CreateDeviceByPassword creates the session as CreateByPassword does.
func (s *fakeSessionStore) CreateDeviceByPassword(ctx context.Context, user grn.GRN, d authn.DeviceOpening,
	_ authn.Verifier) error {
	return s.CreateDevice(ctx, user, d)
}

// open creates the session an opening states.
func (s *fakeSessionStore) open(ctx context.Context, open authn.Opening) error {
	if open.Device != nil {
		return s.CreateDevice(ctx, open.User, *open.Device)
	}
	return s.Create(ctx, open.Browser.Token, open.Browser.Session)
}

// CreateByPassword creates the session: that the password is still the
// one that was checked is the Postgres store's, which the integration
// tests exercise.
func (s *fakeSessionStore) CreateByPassword(ctx context.Context, token string, sess *authn.Session, _ authn.Verifier) error {
	return s.Create(ctx, token, sess)
}

func (s *fakeSessionStore) Get(ctx context.Context, token string) (*authn.Session, error) {
	sess, err := s.read(token)
	if err == nil && s.closing != nil && s.closing(sess.User) {
		return nil, user.ErrAccountClosing
	}
	return sess, err
}

func (s *fakeSessionStore) GetClosing(_ context.Context, token string) (*authn.Session, error) {
	s.mu.Lock()
	s.closingReads++
	s.mu.Unlock()
	return s.read(token)
}

func (s *fakeSessionStore) read(token string) (*authn.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[token]
	if !ok {
		return nil, authn.ErrSessionNotFound
	}
	if sess.SignedInAt.IsZero() {
		sess.SignedInAt = sess.CreatedAt
	}
	return sess, nil
}

func (s *fakeSessionStore) Delete(_ context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.byID, token)
	return nil
}

// Refresh answers every refresh token not live: the double holds no
// CLI session, which the integration tests exercise against Postgres.
func (s *fakeSessionStore) Refresh(context.Context, string, authn.CLITokens) (*authn.Session, error) {
	return nil, authn.ErrRefreshTokenNotLive
}

// RefreshDevice answers every refresh token not live, as Refresh does.
func (s *fakeSessionStore) RefreshDevice(context.Context, string, string, string, authn.CLITokens) (*authn.Session, error) {
	return nil, authn.ErrRefreshTokenNotLive
}

func (s *fakeSessionStore) List(_ context.Context, user grn.GRN) ([]*authn.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*authn.Session
	for _, sess := range s.byID {
		if sess.User == user {
			out = append(out, sess)
		}
	}
	return out, nil
}

func (s *fakeSessionStore) Revoke(_ context.Context, user grn.GRN, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, sess := range s.byID {
		if sess.User == user && sess.ID == id {
			delete(s.byID, token)
			return nil
		}
	}
	return authn.ErrSessionNotFound
}

// fakeDeviceStore is an authn.DeviceStore double: it records what was
// issued and answers every poll with poll.
type fakeDeviceStore struct {
	mu     sync.Mutex
	issued []string
	poll   authn.PollResult
}

func (s *fakeDeviceStore) Issue(_ context.Context, grant authn.DeviceGrant, clientName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issued = append(s.issued, clientName)
	return nil
}

func (s *fakeDeviceStore) Decide(context.Context, string, *authn.Session, bool) error {
	return authn.ErrDeviceCodeNotPending
}

func (s *fakeDeviceStore) Poll(context.Context, string, authn.CLITokens) (authn.PollResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.poll.Outcome == "" {
		return authn.PollResult{}, authn.ErrDeviceCodeUnknown
	}
	return s.poll, nil
}

// fakeOAuthStateStore is an in-memory authn.OAuthStateStore double. It
// holds each live state's expiry, as the table holds a row's.
type fakeOAuthStateStore struct {
	mu       sync.Mutex
	expiryOf map[string]time.Time
	askedOf  map[string]authn.LoginAsked
}

func newFakeOAuthStateStore() *fakeOAuthStateStore {
	return &fakeOAuthStateStore{expiryOf: map[string]time.Time{}, askedOf: map[string]authn.LoginAsked{}}
}

func (s *fakeOAuthStateStore) Issue(_ context.Context, state string, ttl time.Duration, asked authn.LoginAsked) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	// The store the double stands in for prunes on every issue and
	// refuses past MaxLiveOAuthStates live states; the double decides
	// the same way, so a test meets the bound the real store enforces.
	for held, expiry := range s.expiryOf {
		if !now.Before(expiry) {
			delete(s.expiryOf, held)
		}
	}
	if len(s.expiryOf) >= authn.MaxLiveOAuthStates {
		return authn.ErrOAuthStateRateLimited
	}
	s.expiryOf[state] = now.Add(ttl)
	s.askedOf[state] = asked
	return nil
}

func (s *fakeOAuthStateStore) Asked(_ context.Context, state string) (authn.LoginAsked, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	expiry, ok := s.expiryOf[state]
	if !ok || !time.Now().UTC().Before(expiry) {
		return authn.LoginAsked{}, authn.ErrOAuthStateNotLive
	}
	return s.askedOf[state], nil
}

func (s *fakeOAuthStateStore) Consume(ctx context.Context, state string) (authn.LoginAsked, error) {
	asked, err := s.Asked(ctx, state)
	if err != nil {
		return authn.LoginAsked{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expiryOf, state)
	delete(s.askedOf, state)
	return asked, nil
}

// fakeSignInStore is an in-memory authn.SignInStore double over the
// stores an account's parts are in, as one transaction writes them.
type fakeSignInStore struct {
	f    *fixture
	mu   sync.Mutex
	held map[string]grn.GRN
	// addresses is the address each way last verified, and changes what
	// was added or taken off.
	addresses map[string]*authn.VerifiedAddress
	changes   []fakeSignInChange
	added     map[string]time.Time
	// ended is what a notice ended, and until when.
	ended []string
	// finds counts the times an account was looked for.
	finds int
}

func signInKey(w authn.SignIn) string { return string(w.Kind) + string(w.Hash[:]) }

func (s *fakeSignInStore) Find(ctx context.Context, w authn.SignIn) (grn.GRN, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finds++
	return s.find(ctx, w)
}

func (s *fakeSignInStore) find(ctx context.Context, w authn.SignIn) (grn.GRN, error) {
	if g, ok := s.held[signInKey(w)]; ok {
		// A deleted user's way to sign in went with them.
		if _, err := s.f.users.Get(ctx, g); err == nil {
			return g, nil
		}
		return grn.GRN{}, authn.ErrSignInNotFound
	}
	if _, err := s.f.users.Get(ctx, w.Former); err != nil {
		return grn.GRN{}, authn.ErrSignInNotFound
	}
	s.held[signInKey(w)] = w.Former
	return w.Former, nil
}

func (s *fakeSignInStore) CreateAccount(ctx context.Context, a authn.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.find(ctx, a.SignIn); err == nil {
		return authn.ErrSignInTaken
	}
	if err := s.f.users.Create(ctx, a.User); err != nil {
		return err
	}
	if a.Verifier != "" {
		if err := s.f.credentials.Create(ctx, a.User.GRN, a.Verifier); err != nil {
			s.f.users.remove(a.User.GRN)
			return err
		}
	}
	s.held[signInKey(a.SignIn)] = a.User.GRN
	s.keepAddress(a.SignIn, a.Address)
	return nil
}

// fakeOrgStore is an in-memory org.Store double for the org, group,
// project, membership, and invitation methods the API exercises.
type fakeOrgStore struct {
	org.Store
	mu sync.Mutex
	// installed is what a deletion reaches in other organizations.
	installed []org.InstalledApp
	// erasing is the organizations whose deletion is past taking back.
	erasing map[string]bool
	// erasingSince is when the erasings began, now where it is zero, and
	// deleteErr what DeleteOrg answers of one.
	erasingSince time.Time
	deleteErr    error
	// installations and instances are what CountOrgContents answers of them.
	installations, instances int
	orgs                     map[string]*org.Organization
	groups                   map[string]*org.Group
	groupMembers             map[string][]grn.GRN
	projects                 map[string]*org.Project
	projectMembers           map[string][]grn.GRN
	members                  map[string]*org.Membership
	invitations              map[string]*org.Invitation
	grants                   []*org.GroupGrant
	// faces is what GroupFaces answers, and groupPatches what
	// UpdateGroup was given.
	faces        map[grn.GRN]org.GroupFace
	groupPatches []org.GroupPatch
	accepted     map[string]bool
	// addresses is the verified address each user signs in with, as
	// user_sign_ins holds it (ADR-0359).
	addresses map[grn.GRN]mail.Hash
	claims    int
	// completeErr is what CompleteInvitationClaim answers; nil
	// completes it.
	completeErr error
}

func newFakeOrgStore() *fakeOrgStore {
	return &fakeOrgStore{
		orgs:           map[string]*org.Organization{},
		groups:         map[string]*org.Group{},
		groupMembers:   map[string][]grn.GRN{},
		projects:       map[string]*org.Project{},
		projectMembers: map[string][]grn.GRN{},
		members:        map[string]*org.Membership{},
		invitations:    map[string]*org.Invitation{},
		accepted:       map[string]bool{},
		addresses:      map[grn.GRN]mail.Hash{},
	}
}

func memberKey(orgGRN, userGRN grn.GRN) string { return orgGRN.String() + "|" + userGRN.String() }

func (s *fakeOrgStore) CreateOrg(ctx context.Context, o *org.Organization, members ...*org.Membership) error {
	s.mu.Lock()
	s.orgs[o.GRN.String()] = o
	s.mu.Unlock()
	for _, m := range members {
		if err := s.AddMember(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (s *fakeOrgStore) GetOrg(_ context.Context, g grn.GRN) (*org.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orgs[g.String()]
	if !ok {
		return nil, org.ErrOrgNotFound
	}
	return o, nil
}

func (s *fakeOrgStore) UpdateOrg(_ context.Context, g grn.GRN, p org.Patch) (*org.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orgs[g.String()]
	if !ok {
		return nil, org.ErrOrgNotFound
	}
	name := o.Name
	if p.Name != nil {
		name = *p.Name
	}
	updated := org.NewOrganization(g, name)
	if p.Errands != nil {
		updated.Errands = *p.Errands
	}
	updated.BotInternet, updated.BotHosts = o.BotInternet, o.BotHosts
	if p.BotInternet != nil {
		updated.BotInternet = *p.BotInternet
	}
	if p.BotHosts != nil {
		updated.BotHosts = *p.BotHosts
	}
	s.orgs[g.String()] = updated
	return updated, nil
}

// raise fills the collection a request's context carries with the marks
// a delete of the real store raises in its transaction, as the store
// does (ADR-0165 item 3): a request that does not wait for them is
// answered before the policy service has applied what it removed.
func raise(ctx context.Context, kind string, owner grn.GRN) {
	r := policyfeed.RaisedIn(ctx)
	if r == nil {
		return
	}
	switch kind {
	case "org":
		r.Add(policyfeed.Entity{Type: policyfeed.OrgType, ID: owner.String()},
			policyfeed.Entity{Type: policyfeed.OrgMembersType, ID: owner.String()})
	case "group":
		r.Add(policyfeed.Entity{Type: policyfeed.TeamType, ID: owner.String()},
			policyfeed.Entity{Type: policyfeed.ScopedRoleLinkType, ID: owner.String()})
	case "project":
		r.Add(policyfeed.Entity{Type: policyfeed.ProjectType, ID: owner.String()},
			policyfeed.Entity{Type: policyfeed.ScopedRoleLinkType, ID: owner.String()})
	}
}

func (s *fakeOrgStore) DeleteOrg(ctx context.Context, g grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[g.String()]; !ok {
		return org.ErrOrgNotFound
	}
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.orgs, g.String())
	delete(s.erasing, g.String())
	raise(ctx, "org", g)
	return nil
}

func (s *fakeOrgStore) DeletionReach(_ context.Context, g grn.GRN) (org.Reach, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reach := org.Reach{Installed: s.installed}
	for _, m := range s.members {
		if m.Organization == g {
			reach.Members = append(reach.Members, m.User)
		}
	}
	return reach, nil
}

func (s *fakeOrgStore) BeginDeletion(ctx context.Context, g grn.GRN, confirmed org.Confirmation) error {
	reach, err := s.DeletionReach(ctx, g)
	if err != nil {
		return err
	}
	return confirmed.Check(reach)
}

func (s *fakeOrgStore) Erasing(_ context.Context, g grn.GRN) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.erasing[g.String()], nil
}

func (s *fakeOrgStore) BeginErasing(_ context.Context, g, _ grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[g.String()]; !ok {
		return org.ErrOrgNotFound
	}
	if s.erasing == nil {
		s.erasing = map[string]bool{}
	}
	s.erasing[g.String()] = true
	return nil
}

func (s *fakeOrgStore) ErasingOrgs(context.Context) ([]org.Erasing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []org.Erasing
	since := cmp.Or(s.erasingSince, time.Now())
	for g := range s.erasing {
		of, err := grn.Parse(g)
		if err != nil {
			return nil, err
		}
		out = append(out, org.Erasing{Org: of, By: grn.New(grn.RootOwner, user.ServiceType, "owner"), Since: since})
	}
	return out, nil
}

func (s *fakeOrgStore) ListOrgsByMember(_ context.Context, userGRN grn.GRN, _ listfilter.Filter) ([]*org.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*org.Organization{}
	for _, m := range s.members {
		if m.User == userGRN {
			out = append(out, s.orgs[m.Organization.String()])
		}
	}
	return out, nil
}

func (s *fakeOrgStore) RolesByMember(_ context.Context, userGRN grn.GRN, orgGRNs []grn.GRN) (map[grn.GRN]org.Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[grn.GRN]org.Role{}
	for _, m := range s.members {
		if m.User == userGRN && slices.Contains(orgGRNs, m.Organization) {
			out[m.Organization] = m.Role
		}
	}
	return out, nil
}

func (s *fakeOrgStore) ListActiveOrgsByMember(_ context.Context, userGRN grn.GRN) ([]*org.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*org.Organization{}
	for _, m := range s.members {
		if m.User == userGRN && m.SuspendedAt == nil {
			out = append(out, s.orgs[m.Organization.String()])
		}
	}
	return out, nil
}

func (s *fakeOrgStore) CreateGroup(_ context.Context, g *org.Group) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groups[g.GRN.String()] = g
	return nil
}

func (s *fakeOrgStore) GetGroup(_ context.Context, g grn.GRN) (*org.Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gr, ok := s.groups[g.String()]
	if !ok {
		return nil, org.ErrGroupNotFound
	}
	return gr, nil
}

func (s *fakeOrgStore) ListGroups(_ context.Context, orgGRN grn.GRN, _ listfilter.Filter) ([]*org.Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*org.Group{}
	for _, gr := range s.groups {
		if gr.Organization == orgGRN {
			out = append(out, gr)
		}
	}
	slices.SortFunc(out, func(a, b *org.Group) int {
		return strings.Compare(a.GRN.String(), b.GRN.String())
	})
	return out, nil
}

// SearchGroups answers the org's groups whose name holds the needle,
// case aside, in ListGroups' order.
func (s *fakeOrgStore) SearchGroups(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*org.Group, error) {
	all, err := s.ListGroups(ctx, orgGRN, listfilter.Filter{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(gr *org.Group) bool {
		return !strings.Contains(strings.ToLower(gr.Name), strings.ToLower(n.Text()))
	}), nil
}

func (s *fakeOrgStore) UpdateGroup(_ context.Context, g grn.GRN, p org.GroupPatch) (*org.Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gr, ok := s.groups[g.String()]
	if !ok {
		return nil, org.ErrGroupNotFound
	}
	s.groupPatches = append(s.groupPatches, p)
	name := gr.Name
	if p.Name != nil {
		name = *p.Name
	}
	roles := gr.Roles
	if p.Roles != nil {
		roles = p.Roles
	}
	updated := org.NewGroup(g, name, gr.Organization, roles...)
	updated.Parent = gr.Parent
	if p.Parent != nil {
		updated.Parent = *p.Parent
	}
	s.groups[g.String()] = updated
	return updated, nil
}

// GroupFaces answers what a test put in faces.
func (s *fakeOrgStore) GroupFaces(_ context.Context, groups ...grn.GRN) (map[grn.GRN]org.GroupFace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[grn.GRN]org.GroupFace{}
	for _, g := range groups {
		if face, ok := s.faces[g]; ok {
			out[g] = face
		}
	}
	return out, nil
}

// GroupsAbove walks up the parents. What a place is refused for is the
// store's, whose tests hold it.
func (s *fakeOrgStore) GroupsAbove(_ context.Context, groups ...grn.GRN) (map[grn.GRN][]org.GroupRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[grn.GRN][]org.GroupRef{}
	for _, g := range groups {
		for at := s.groups[g.String()]; at != nil && !at.Parent.IsZero(); {
			at = s.groups[at.Parent.String()]
			out[g] = append(out[g], org.GroupRef{GRN: at.GRN, Name: at.Name})
		}
	}
	return out, nil
}

func (s *fakeOrgStore) DeleteGroup(ctx context.Context, g grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.groups[g.String()]; !ok {
		return org.ErrGroupNotFound
	}
	delete(s.groups, g.String())
	delete(s.groupMembers, g.String())
	raise(ctx, "group", g)
	return nil
}

// ListMemberGroups ignores paging, as ListGroups here does.
func (s *fakeOrgStore) ListMemberGroups(_ context.Context, orgGRN, memberGRN grn.GRN, _ listfilter.Filter) ([]*org.Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*org.Group{}
	for key, members := range s.groupMembers {
		gr, ok := s.groups[key]
		if !ok || gr.Organization != orgGRN || !slices.Contains(members, memberGRN) {
			continue
		}
		out = append(out, gr)
	}
	slices.SortFunc(out, func(a, b *org.Group) int { return strings.Compare(a.GRN.String(), b.GRN.String()) })
	return out, nil
}

// PutGroupGrant admits a resource the group's organization is, or a
// project of it, as the store does.
func (s *fakeOrgStore) PutGroupGrant(_ context.Context, g *org.GroupGrant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	gr, ok := s.groups[g.Group.String()]
	if !ok {
		return org.ErrGrantResource
	}
	p, isProject := s.projects[g.Resource.String()]
	if g.Resource != gr.Organization && (!isProject || p.Organization != gr.Organization) {
		return org.ErrGrantResource
	}
	stored := *g
	stored.ResourceName = g.Resource.Identifier
	s.grants = slices.DeleteFunc(s.grants, func(o *org.GroupGrant) bool {
		return o.Group == g.Group && o.Resource == g.Resource
	})
	s.grants = append(s.grants, &stored)
	return nil
}

func (s *fakeOrgStore) DeleteGroupGrant(_ context.Context, group, resource grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.grants)
	s.grants = slices.DeleteFunc(s.grants, func(o *org.GroupGrant) bool {
		return o.Group == group && o.Resource == resource
	})
	if len(s.grants) == n {
		return org.ErrGroupGrantNotFound
	}
	return nil
}

func (s *fakeOrgStore) ListGroupGrants(_ context.Context, groups ...grn.GRN) ([]*org.GroupGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*org.GroupGrant
	for _, g := range s.grants {
		if slices.Contains(groups, g.Group) {
			out = append(out, g)
		}
	}
	return out, nil
}

// ListMemberAccess answers the membership's role and each grant of a
// group the member is in, all held, or all suspended while the member
// is: the standing a registered bot's entry takes is the store's, read
// against Postgres.
func (s *fakeOrgStore) ListMemberAccess(_ context.Context, orgGRN, member grn.GRN) ([]org.AccessEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []org.AccessEntry
	standing := org.AccessHeld
	if m, ok := s.members[memberKey(orgGRN, member)]; ok && m.SuspendedAt != nil {
		standing = org.AccessSuspended
	}
	if m, ok := s.members[memberKey(orgGRN, member)]; ok {
		out = append(out, org.AccessEntry{
			Resource: orgGRN, ResourceName: orgGRN.Identifier, Role: m.Role,
			Source: org.AccessFromMembership, SourceGRN: orgGRN, SourceName: orgGRN.Identifier,
			Standing: standing,
		})
	}
	for _, g := range s.grants {
		if slices.Contains(s.groupMembers[g.Group.String()], member) {
			out = append(out, org.AccessEntry{
				Resource: g.Resource, ResourceName: g.ResourceName, Role: g.Role,
				Source: org.AccessFromGroup, SourceGRN: g.Group, SourceName: s.groups[g.Group.String()].Name,
				Standing: standing,
			})
		}
	}
	return out, nil
}

func (s *fakeOrgStore) AddGroupMember(_ context.Context, groupGRN, memberGRN grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.groups[groupGRN.String()]; !ok {
		return org.ErrGroupNotFound
	}
	if slices.Contains(s.groupMembers[groupGRN.String()], memberGRN) {
		return errorx.New(errorx.KindAlreadyExists, "group member already exists")
	}
	s.groupMembers[groupGRN.String()] = append(s.groupMembers[groupGRN.String()], memberGRN)
	return nil
}

func (s *fakeOrgStore) RemoveGroupMember(_ context.Context, groupGRN, memberGRN grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := groupGRN.String()
	// A Group that does not exist holds no members either, so it takes
	// the same answer here as it does from the store.
	if !slices.Contains(s.groupMembers[k], memberGRN) {
		return org.ErrGroupMemberNotFound
	}
	s.groupMembers[k] = slices.DeleteFunc(s.groupMembers[k], func(m grn.GRN) bool { return m == memberGRN })
	return nil
}

func (s *fakeOrgStore) ListGroupMembers(_ context.Context, groupGRN grn.GRN) ([]grn.GRN, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.groupMembers[groupGRN.String()]), nil
}

func (s *fakeOrgStore) CreateProject(_ context.Context, p *org.Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects[p.GRN.String()] = p
	return nil
}

func (s *fakeOrgStore) GetProject(_ context.Context, g grn.GRN) (*org.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[g.String()]
	if !ok {
		return nil, org.ErrProjectNotFound
	}
	return p, nil
}

func (s *fakeOrgStore) ListProjects(_ context.Context, orgGRN grn.GRN, _ listfilter.Filter) ([]*org.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*org.Project{}
	for _, p := range s.projects {
		if p.Organization == orgGRN {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b *org.Project) int {
		return strings.Compare(a.GRN.String(), b.GRN.String())
	})
	return out, nil
}

func (s *fakeOrgStore) UpdateProject(_ context.Context, g grn.GRN, patch org.ProjectPatch) (*org.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[g.String()]
	if !ok {
		return nil, org.ErrProjectNotFound
	}
	name := p.Name
	if patch.Name != nil {
		name = *patch.Name
	}
	roles := p.Roles
	if patch.Roles != nil {
		roles = patch.Roles
	}
	updated := org.NewProject(g, name, p.Organization, roles...)
	s.projects[g.String()] = updated
	return updated, nil
}

func (s *fakeOrgStore) DeleteProject(ctx context.Context, g grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[g.String()]; !ok {
		return org.ErrProjectNotFound
	}
	delete(s.projects, g.String())
	delete(s.projectMembers, g.String())
	raise(ctx, "project", g)
	return nil
}

func (s *fakeOrgStore) AddProjectMember(_ context.Context, projectGRN, memberGRN grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[projectGRN.String()]; !ok {
		return org.ErrProjectNotFound
	}
	if slices.Contains(s.projectMembers[projectGRN.String()], memberGRN) {
		return errorx.New(errorx.KindAlreadyExists, "project member already exists")
	}
	s.projectMembers[projectGRN.String()] = append(s.projectMembers[projectGRN.String()], memberGRN)
	return nil
}

func (s *fakeOrgStore) RemoveProjectMember(_ context.Context, projectGRN, memberGRN grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := projectGRN.String()
	if !slices.Contains(s.projectMembers[k], memberGRN) {
		return org.ErrProjectMemberNotFound
	}
	s.projectMembers[k] = slices.DeleteFunc(s.projectMembers[k], func(m grn.GRN) bool { return m == memberGRN })
	return nil
}

func (s *fakeOrgStore) ListProjectMembers(_ context.Context, projectGRN grn.GRN) ([]grn.GRN, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.projectMembers[projectGRN.String()]), nil
}

func (s *fakeOrgStore) AddMember(_ context.Context, m *org.Membership) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memberKey(m.Organization, m.User)
	if _, ok := s.members[k]; ok {
		return org.ErrMemberAlreadyExists
	}
	s.members[k] = m
	return nil
}

func (s *fakeOrgStore) GetMember(_ context.Context, orgGRN, userGRN grn.GRN) (*org.Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[memberKey(orgGRN, userGRN)]
	if !ok {
		return nil, org.ErrMemberNotFound
	}
	return m, nil
}

func (s *fakeOrgStore) ListMembers(_ context.Context, orgGRN grn.GRN) ([]*org.Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*org.Membership{}
	for _, m := range s.members {
		if m.Organization == orgGRN {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *fakeOrgStore) SetMemberRole(_ context.Context, orgGRN, userGRN grn.GRN, role, authorizedAs org.Role) (*org.Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[memberKey(orgGRN, userGRN)]
	if !ok {
		return nil, org.ErrMemberNotFound
	}
	if authorizedAs != "" && m.Role != authorizedAs {
		return nil, org.ErrRoleChanged
	}
	if m.Role == org.RoleOwner && role != org.RoleOwner && m.SuspendedAt == nil && s.ownersLocked(orgGRN) <= 1 {
		return nil, org.ErrLastOwner
	}
	next := *m
	next.Role = role
	s.members[memberKey(orgGRN, userGRN)] = &next
	return &next, nil
}

func (s *fakeOrgStore) RemoveMember(_ context.Context, orgGRN, userGRN grn.GRN, authorizedAs org.Role) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[memberKey(orgGRN, userGRN)]
	if !ok {
		return org.ErrMemberNotFound
	}
	if authorizedAs != "" && m.Role != authorizedAs {
		return org.ErrRoleChanged
	}
	if m.Role == org.RoleOwner && m.SuspendedAt == nil && s.ownersLocked(orgGRN) <= 1 {
		return org.ErrLastOwner
	}
	delete(s.members, memberKey(orgGRN, userGRN))
	return nil
}

func (s *fakeOrgStore) TransferOwnership(_ context.Context, orgGRN, from, to grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.members[memberKey(orgGRN, from)]
	if !ok {
		return org.ErrMemberNotFound
	}
	t, ok := s.members[memberKey(orgGRN, to)]
	if !ok {
		return org.ErrMemberNotFound
	}
	if f.Role != org.RoleOwner {
		return org.ErrNotOwner
	}
	if t.Role == org.RoleOwner {
		return org.ErrAlreadyOwner
	}
	fn, tn := *f, *t
	fn.Role, tn.Role = t.Role, org.RoleOwner
	s.members[memberKey(orgGRN, from)] = &fn
	s.members[memberKey(orgGRN, to)] = &tn
	return nil
}

// ownersLocked counts the org's owners who are not suspended, as the
// store does: the last of them cannot go.
func (s *fakeOrgStore) ownersLocked(orgGRN grn.GRN) int {
	n := 0
	for _, m := range s.members {
		if m.Organization == orgGRN && m.Role == org.RoleOwner && m.SuspendedAt == nil {
			n++
		}
	}
	return n
}

func (s *fakeOrgStore) SuspendMember(_ context.Context, orgGRN, userGRN grn.GRN, authorizedAs org.Role) (*org.Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[memberKey(orgGRN, userGRN)]
	if !ok {
		return nil, org.ErrMemberNotFound
	}
	if authorizedAs != "" && m.Role != authorizedAs {
		return nil, org.ErrRoleChanged
	}
	if m.Role == org.RoleOwner && m.SuspendedAt == nil && s.ownersLocked(orgGRN) <= 1 {
		return nil, org.ErrLastOwner
	}
	next := *m
	if next.SuspendedAt == nil {
		at := time.Now().UTC()
		next.SuspendedAt = &at
	}
	s.members[memberKey(orgGRN, userGRN)] = &next
	return &next, nil
}

func (s *fakeOrgStore) ResumeMember(_ context.Context, orgGRN, userGRN grn.GRN, authorizedAs org.Role) (*org.Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[memberKey(orgGRN, userGRN)]
	if !ok {
		return nil, org.ErrMemberNotFound
	}
	if authorizedAs != "" && m.Role != authorizedAs {
		return nil, org.ErrRoleChanged
	}
	next := *m
	next.SuspendedAt = nil
	s.members[memberKey(orgGRN, userGRN)] = &next
	return &next, nil
}

func (s *fakeOrgStore) CreateInvitation(_ context.Context, inv *org.Invitation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invitations[inv.Token] = inv
	return nil
}

func (s *fakeOrgStore) GetInvitation(_ context.Context, token string) (*org.Invitation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, ok := s.invitations[token]
	if !ok {
		return nil, org.ErrInvitationNotFound
	}
	return inv, nil
}

// ListPendingInvitations ignores paging, as ListGroups here does.
func (s *fakeOrgStore) ListPendingInvitations(_ context.Context, orgGRN grn.GRN, _ listfilter.Filter) ([]*org.Invitation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	out := []*org.Invitation{}
	for token, inv := range s.invitations {
		if inv.Organization == orgGRN && !s.accepted[token] && !inv.Expired(now) {
			out = append(out, inv)
		}
	}
	slices.SortFunc(out, func(a, b *org.Invitation) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// holdsInvitation reports whether the token is still stored.
func (s *fakeOrgStore) holdsInvitation(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.invitations[token]
	return ok
}

func (s *fakeOrgStore) RevokeInvitation(_ context.Context, orgGRN grn.GRN, id org.InvitationID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, inv := range s.invitations {
		if inv.ID != id || inv.Organization != orgGRN {
			continue
		}
		if s.accepted[token] {
			return org.ErrInvitationAccepted
		}
		delete(s.invitations, token)
		return nil
	}
	return org.ErrInvitationNotFound
}

func (s *fakeOrgStore) AcceptInvitation(_ context.Context, token string, userGRN grn.GRN) (*org.Membership, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, err := s.claimLocked(token)
	if err != nil {
		return nil, err
	}
	if inv.Email != nil {
		if held, ok := s.addresses[userGRN]; ok && held != *inv.Email {
			return nil, org.ErrInvitationOtherAccount
		}
	}
	m := org.NewMembership(inv.Organization, userGRN, inv.Role)
	k := memberKey(m.Organization, m.User)
	if _, ok := s.members[k]; ok {
		return nil, org.ErrMemberAlreadyExists
	}
	s.members[k] = m
	s.accepted[token] = true
	return m, nil
}

// ClaimInvitation spends the invitation as the store's claim does. The
// double keeps no mark, so the Invitation is returned as created.
func (s *fakeOrgStore) ClaimInvitation(_ context.Context, token string) (*org.Invitation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, err := s.claimLocked(token)
	if err != nil {
		return nil, err
	}
	s.accepted[token] = true
	s.claims++
	return inv, nil
}

// claimed reports how many registration claims succeeded, released
// ones included.
func (s *fakeOrgStore) claimed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.claims
}

func (s *fakeOrgStore) CompleteInvitationClaim(context.Context, *org.Invitation, grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.completeErr
}

func (s *fakeOrgStore) ReleaseInvitationClaim(_ context.Context, inv *org.Invitation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accepted[inv.Token] = false
	return nil
}

// claimLocked answers the invitation a claim on token would spend, or
// the refusal the store gives, in the store's order.
func (s *fakeOrgStore) claimLocked(token string) (*org.Invitation, error) {
	inv, ok := s.invitations[token]
	switch {
	case !ok:
		return nil, org.ErrInvitationNotFound
	case s.accepted[token]:
		return nil, org.ErrInvitationAccepted
	case inv.Expired(time.Now().UTC()):
		return nil, org.ErrInvitationExpired
	}
	return inv, nil
}

// setSignInAddress keeps the address user's last sign-in verified, which
// accepting an invitation is checked against, and forgets it for nil.
func (s *fakeOrgStore) setSignInAddress(user grn.GRN, h *mail.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h == nil {
		delete(s.addresses, user)
		return
	}
	s.addresses[user] = *h
}

// signInAddress answers the address user's last sign-in recorded.
func (s *fakeOrgStore) signInAddress(user grn.GRN) (mail.Hash, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.addresses[user]
	return h, ok
}

// expire moves an invitation's expiry into the past.
func (s *fakeOrgStore) expire(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invitations[token].ExpiresAt = time.Now().UTC().Add(-time.Minute)
}

// spent reports whether an accept or a claim holds the invitation.
func (s *fakeOrgStore) spent(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accepted[token]
}

// fakeBotStore is an in-memory bot.Store double. The API reads
// bots and the assignments holding them; the write methods an
// operator reaches over the machine listener stay unimplemented and
// panic through the embedded interface.
type fakeBotStore struct {
	bot.Store
	mu          sync.Mutex
	bots        map[string]*bot.Bot
	assignments map[string]*bot.Assignment
	events      map[string][]bot.Event
}

// ListEvents answers the events a test put in events, newest first.
func (s *fakeBotStore) ListEvents(_ context.Context, g grn.GRN, f listfilter.Filter) ([]bot.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.events[g.String()]
	if len(all) > f.Limit {
		all = all[:f.Limit]
	}
	return slices.Clone(all), nil
}

func newFakeBotStore() *fakeBotStore {
	return &fakeBotStore{
		bots:        map[string]*bot.Bot{},
		assignments: map[string]*bot.Assignment{},
	}
}

func (s *fakeBotStore) Create(_ context.Context, a *bot.Bot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bots[a.GRN.String()] = a
	return nil
}

// ListOwn answers the bots a test created, as an operator's.
func (s *fakeBotStore) ListOwn(ctx context.Context, orgGRN grn.GRN, only string, f listfilter.Filter) ([]bot.Own, error) {
	all, err := s.ListByOrg(ctx, orgGRN, f)
	var out []bot.Own
	for _, b := range all {
		if only == "" || only == b.GRN.String() {
			out = append(out, bot.Own{GRN: b.GRN, ProvisioningState: b.ProvisioningState, RuntimeState: b.RuntimeState})
		}
	}
	return out, err
}

func (s *fakeBotStore) Get(_ context.Context, g grn.GRN) (*bot.Bot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.bots[g.String()]
	if !ok {
		return nil, bot.ErrBotNotFound
	}
	return a, nil
}

func (s *fakeBotStore) ListByOrg(_ context.Context, orgGRN grn.GRN, _ listfilter.Filter) ([]*bot.Bot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*bot.Bot{}
	for _, a := range s.bots {
		if a.Organization == orgGRN {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b *bot.Bot) int {
		return strings.Compare(a.GRN.String(), b.GRN.String())
	})
	return out, nil
}

func (s *fakeBotStore) Assign(_ context.Context, botGRN, operatorGRN grn.GRN) (*bot.Assignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bots[botGRN.String()]; !ok {
		return nil, bot.ErrBotNotFound
	}
	epoch := 1
	if held, ok := s.assignments[botGRN.String()]; ok {
		epoch = held.Epoch + 1
	}
	a := bot.NewAssignment(botGRN, operatorGRN, epoch)
	s.assignments[botGRN.String()] = a
	return a, nil
}

func (s *fakeBotStore) GetAssignment(_ context.Context, botGRN grn.GRN) (*bot.Assignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.assignments[botGRN.String()]
	if !ok {
		return nil, bot.ErrAssignmentNotFound
	}
	return a, nil
}

// LatestGeneration answers what a store holding no activation does:
// the fake records none, so every bot is one never activated.
func (s *fakeBotStore) LatestGeneration(context.Context, grn.GRN) (*bot.Generation, error) {
	return nil, nil
}

// LatestGenerationsByOrg answers LatestGeneration for every bot.
func (s *fakeBotStore) LatestGenerationsByOrg(context.Context, grn.GRN) (map[grn.GRN]bot.Generation, error) {
	return map[grn.GRN]bot.Generation{}, nil
}

func (s *fakeBotStore) ListAssignmentsByOrg(_ context.Context, orgGRN grn.GRN) ([]*bot.Assignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*bot.Assignment{}
	for key, a := range s.assignments {
		if held, ok := s.bots[key]; ok && held.Organization == orgGRN {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b *bot.Assignment) int {
		return strings.Compare(a.Bot.String(), b.Bot.String())
	})
	return out, nil
}

// ptrTo returns a pointer to v.
func ptrTo[T any](v T) *T { return &v }

// fakeWatchLeases is a watch.Store in memory: one entry per open watch,
// which is what says whether a watch outlived the stream it belonged to.
type fakeWatchLeases struct {
	mu           sync.Mutex
	byID         map[watch.WatchID]grn.GRN
	closeRefused bool
}

func newFakeWatchLeases() *fakeWatchLeases {
	return &fakeWatchLeases{byID: map[watch.WatchID]grn.GRN{}}
}

func (l *fakeWatchLeases) Open(_ context.Context, id watch.WatchID, bot grn.GRN, _ time.Duration) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.byID[id] = bot
	return nil
}

func (l *fakeWatchLeases) Refresh(_ context.Context, id watch.WatchID, _ time.Duration) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, live := l.byID[id]; !live {
		return watch.ErrWatchLapsed
	}
	return nil
}

func (l *fakeWatchLeases) Close(_ context.Context, id watch.WatchID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closeRefused {
		return errorx.New(errorx.KindUnavailable, "watch lease store is gone")
	}
	delete(l.byID, id)
	return nil
}

// refuseClose stands in for a store that held the watch open and is
// gone by the time the stream ends and the lease is dropped.
func (l *fakeWatchLeases) refuseClose() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeRefused = true
}

func (l *fakeWatchLeases) Count(_ context.Context, bot grn.GRN) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	for _, watched := range l.byID {
		if watched == bot {
			count++
		}
	}
	return count, nil
}

// held is how many watches are open in total.
func (l *fakeWatchLeases) held() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.byID)
}

// fakeTurnEvents is the watch.Relay a forwarded event arrives over. The
// process that received it from an adapter is another one (ADR-0017), so
// announcing here is what that process does and the receiver registered
// below is this one.
type fakeTurnEvents struct {
	mu      sync.Mutex
	deliver func(grn.GRN, watch.Event)
	ready   chan struct{}
	once    sync.Once
}

func newFakeTurnEvents() *fakeTurnEvents {
	return &fakeTurnEvents{ready: make(chan struct{})}
}

func (r *fakeTurnEvents) Announce(_ context.Context, bot grn.GRN, e watch.Event, _ *watch.Fence) error {
	r.mu.Lock()
	deliver := r.deliver
	r.mu.Unlock()
	if deliver != nil {
		deliver(bot, e)
	}
	return nil
}

func (r *fakeTurnEvents) Receive(ctx context.Context, deliver func(grn.GRN, watch.Event)) error {
	r.mu.Lock()
	r.deliver = deliver
	r.mu.Unlock()
	r.once.Do(func() { close(r.ready) })
	<-ctx.Done()
	return nil
}

// fakePasswordCredentialStore is an in-memory
// authn.PasswordCredentialStore double.
type fakePasswordCredentialStore struct {
	mu             sync.Mutex
	byUser         map[string]authn.Verifier
	replaceRefused bool
	createRefused  bool
	// beforeReplace, where it is set, is called by a Replace before it
	// looks at what is stored.
	beforeReplace func()
}

func newFakePasswordCredentialStore() *fakePasswordCredentialStore {
	return &fakePasswordCredentialStore{byUser: map[string]authn.Verifier{}}
}

// Create records the first verifier for a user. A second one is a
// conflict, as the table's primary key makes it.
func (s *fakePasswordCredentialStore) Create(_ context.Context, userGRN grn.GRN, v authn.Verifier) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.createRefused {
		return errorx.New(errorx.KindUnavailable, "password credential store is gone")
	}
	if _, held := s.byUser[userGRN.String()]; held {
		return errorx.New(errorx.KindAlreadyExists, "password credential exists")
	}
	s.byUser[userGRN.String()] = v
	return nil
}

func (s *fakePasswordCredentialStore) Get(_ context.Context, userGRN grn.GRN) (authn.Verifier, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, held := s.byUser[userGRN.String()]
	if !held {
		return "", authn.ErrPasswordCredentialNotFound
	}
	return v, nil
}

func (s *fakePasswordCredentialStore) Replace(_ context.Context, userGRN grn.GRN, held, fresh authn.Verifier) error {
	if s.beforeReplace != nil {
		s.beforeReplace()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.replaceRefused {
		return errorx.New(errorx.KindUnavailable, "password credential store is gone")
	}
	if s.byUser[userGRN.String()] != held {
		return authn.ErrPasswordRejected
	}
	s.byUser[userGRN.String()] = fresh
	return nil
}

// Change writes over the verifier held. Ending the other sign-ins and
// recording the change are the Postgres statement's, which the
// integration tests exercise.
func (s *fakePasswordCredentialStore) Change(_ context.Context, userGRN grn.GRN, held, fresh authn.Verifier, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byUser[userGRN.String()] != held {
		return authn.ErrPasswordRejected
	}
	s.byUser[userGRN.String()] = fresh
	return nil
}

// refuseReplace stands in for a store that answered the read a sign-in
// needed and is gone by the write that follows it.
func (s *fakePasswordCredentialStore) refuseReplace() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replaceRefused = true
}

// refuseCreates stands in, while on, for a store that is gone by the
// time a registration writes the credential.
func (s *fakePasswordCredentialStore) refuseCreates(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.createRefused = on
}

// held returns the verifier stored for a user, so a test can read what
// a sign-in left behind.
func (s *fakePasswordCredentialStore) held(userGRN grn.GRN) authn.Verifier {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byUser[userGRN.String()]
}

// fakeSignUpAttemptStore is an in-memory authn.SignUpAttemptStore
// double. It holds each live sign-up's client and expiry, as the table
// holds a row's.
type fakeSignUpAttemptStore struct {
	mu   sync.Mutex
	live map[string]fakeSignUp
}

type fakeSignUp struct {
	client authn.Client
	expiry time.Time
}

func newFakeSignUpAttemptStore() *fakeSignUpAttemptStore {
	return &fakeSignUpAttemptStore{live: map[string]fakeSignUp{}}
}

// Record decides as the statement it stands in for decides: it prunes
// what lapsed and writes nothing past MaxLiveSignUps, or past
// MaxSignUpsPerNetwork or MaxSignUpsPerClient for client.
func (s *fakeSignUpAttemptStore) Record(_ context.Context, attempt string, client authn.Client) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	fromClient, fromNetwork := 0, 0
	for held, row := range s.live {
		if !now.Before(row.expiry) {
			delete(s.live, held)
			continue
		}
		if row.client.Address == client.Address {
			fromClient++
		}
		if client.Network != "" && row.client.Network == client.Network {
			fromNetwork++
		}
	}
	if len(s.live) >= authn.MaxLiveSignUps || fromClient >= authn.MaxSignUpsPerClient || fromNetwork >= authn.MaxSignUpsPerNetwork {
		return authn.ErrSignUpRateLimited
	}
	s.live[attempt] = fakeSignUp{client: client, expiry: now.Add(authn.SignUpWindow)}
	return nil
}

// clients answers the client of each live sign-up.
func (s *fakeSignUpAttemptStore) clients() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.live))
	for _, row := range s.live {
		out = append(out, row.client.Address)
	}
	return out
}

// fill records n sign-ups from distinct clients, standing in for a
// deployment-wide flood.
func (s *fakeSignUpAttemptStore) fill(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	expiry := time.Now().UTC().Add(authn.SignUpWindow)
	for i := range n {
		s.live[fmt.Sprintf("filled-%d", i)] = fakeSignUp{client: authn.Client{Address: fmt.Sprintf("filled-client-%d", i)}, expiry: expiry}
	}
}

// fakePasswordAttemptStore is an in-memory
// authn.PasswordAttemptStore double. It holds each live attempt, as the
// table holds a row.
type fakePasswordAttemptStore struct {
	mu             sync.Mutex
	live           map[string]authn.PasswordAttempt
	releaseRefused bool
}

func newFakePasswordAttemptStore() *fakePasswordAttemptStore {
	return &fakePasswordAttemptStore{live: map[string]authn.PasswordAttempt{}}
}

// Record writes nothing past any of the bounds, so a test meets
// the ones the real store enforces.
func (s *fakePasswordAttemptStore) Record(_ context.Context, a authn.PasswordAttempt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	signIns, ofClient, ofNetwork, ofHolder, ofName := 0, 0, 0, 0, 0
	for _, held := range s.live {
		if !held.Apart() {
			signIns++
		}
		if held.Client.Address == a.Client.Address {
			ofClient++
		}
		if a.Client.Network != "" && held.Client.Network == a.Client.Network {
			ofNetwork++
		}
		if held.Holder == a.Holder {
			ofHolder++
		}
		if held.Name == a.Name {
			ofName++
		}
	}
	if ofHolder >= authn.MaxPasswordAttemptsPerHolder || ofName >= int(a.MaxPerName()) ||
		!a.Apart() && (signIns >= authn.MaxLivePasswordAttempts || ofClient >= authn.MaxPasswordAttemptsPerClient ||
			ofNetwork >= authn.MaxPasswordAttemptsPerNetwork) {
		return authn.ErrPasswordAttemptRateLimited
	}
	s.live[a.ID] = a
	return nil
}

func (s *fakePasswordAttemptStore) Release(_ context.Context, attempt string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.releaseRefused {
		return errorx.New(errorx.KindUnavailable, "password attempt store is gone")
	}
	delete(s.live, attempt)
	return nil
}

// refuseRelease stands in for a store that recorded the attempt and is
// gone by the time the verification that succeeded frees it.
func (s *fakePasswordAttemptStore) refuseRelease() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseRefused = true
}

// fill records n attempts of others, standing in for the verifications
// callers already drove. Filling the store directly rather than through
// the endpoint keeps the test off n Argon2id computations, which are the
// cost the bound exists to refuse.
func (s *fakePasswordAttemptStore) fill(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range n {
		id := fmt.Sprintf("filled-%d", i)
		s.live[id] = authn.NewSignInAttempt(id, authn.Client{Address: "client of " + id}, "name of "+id)
	}
}

// releaseOne frees a single sign-in's slot, standing in for a
// verification that succeeded.
func (s *fakePasswordAttemptStore) releaseOne() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, held := range s.live {
		if !held.Apart() {
			delete(s.live, id)
			return
		}
	}
}

// connectorApp is garam-bot-connector as migration 000088 writes it.
func connectorApp() *app.App {
	return &app.App{
		GRN: grn.New(grn.RootOwner, app.AppType, "garam-bot-connector"), Slug: "garam-bot-connector",
		Name: "garam-bot connector", Visibility: app.VisibilityPublic, RequestedActions: []string{},
		RequestsBotHosting: true, Instances: app.InstancesMany, Delivery: app.DeliveryPull,
		MachineOperations: []string{
			"GET /cluster-connection/v1alpha1/clusters/self/declarations",
			"POST /cluster-connection/v1alpha1/clusters/self/reports",
		},
	}
}

// fakeAppStore holds apps, installations and instances in memory and
// answers as the Postgres store does. It starts with the connector, as
// every deployment does.
type fakeAppStore struct {
	// contactReads counts the reads of contacts.
	contactReads  int
	mu            sync.Mutex
	apps          map[string]*app.App
	installations map[string]*app.Installation
	instances     map[string]*app.Instance
	// installed counts every installation written, so each is answered
	// an incarnation no earlier one held, as gen_random_uuid() does.
	installed int
	// slugs are those taken, deleted apps' included; keys each app's.
	slugs map[string]bool
	keys  map[string][]app.AppKey
	// contacts are the instances' last contacts, by GRN.
	contacts map[string]time.Time
	// deleteFails refuses every deletion of an installation.
	deleteFails error
}

func newFakeAppStore() *fakeAppStore {
	connector := connectorApp()
	return &fakeAppStore{
		apps:          map[string]*app.App{connector.GRN.String(): connector},
		installations: map[string]*app.Installation{},
		instances:     map[string]*app.Instance{},
		slugs:         map[string]bool{connector.Slug: true},
		keys:          map[string][]app.AppKey{},
	}
}

// addApp registers a.
func (s *fakeAppStore) addApp(a *app.App) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apps[a.GRN.String()] = a
}

func (s *fakeAppStore) GetApp(_ context.Context, g grn.GRN) (*app.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.apps[g.String()]
	if !ok {
		return nil, app.ErrAppNotFound
	}
	answered := *a
	return &answered, nil
}

func (s *fakeAppStore) ListApps(_ context.Context, orgGRN grn.GRN) ([]*app.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*app.App
	for _, a := range s.apps {
		if a.Visibility == app.VisibilityPublic || a.GRN.Organization == orgGRN.Identifier {
			answered := *a
			out = append(out, &answered)
		}
	}
	slices.SortFunc(out, func(a, b *app.App) int { return strings.Compare(a.GRN.String(), b.GRN.String()) })
	return out, nil
}

func (s *fakeAppStore) CreateInstallation(_ context.Context, i *app.Installation) (*app.Installation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.installations[i.GRN.String()]; ok {
		return nil, app.ErrInstallationExists
	}
	stored := *i
	s.installed++
	stored.Incarnation = fmt.Sprintf("00000000-0000-0000-0000-%012d", s.installed)
	s.installations[i.GRN.String()] = &stored
	answered := stored
	return &answered, nil
}

func (s *fakeAppStore) GetInstallation(_ context.Context, g grn.GRN) (*app.Installation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.installations[g.String()]
	if !ok {
		return nil, app.ErrInstallationNotFound
	}
	answered := *i
	return &answered, nil
}

func (s *fakeAppStore) ListInstallations(_ context.Context, orgGRN grn.GRN) ([]*app.Installation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*app.Installation
	for _, i := range s.installations {
		if i.Organization == orgGRN {
			answered := *i
			out = append(out, &answered)
		}
	}
	slices.SortFunc(out, func(a, b *app.Installation) int { return strings.Compare(a.GRN.String(), b.GRN.String()) })
	return out, nil
}

func (s *fakeAppStore) DeleteInstallation(_ context.Context, g grn.GRN, _ app.Ending) ([]grn.GRN, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleteFails != nil {
		return nil, s.deleteFails
	}
	if _, ok := s.installations[g.String()]; !ok {
		return nil, app.ErrInstallationNotFound
	}
	delete(s.installations, g.String())
	var removed []grn.GRN
	for k, i := range s.instances {
		if i.Installation == g {
			removed = append(removed, i.GRN)
			delete(s.instances, k)
		}
	}
	return removed, nil
}

func (s *fakeAppStore) CreateInstance(_ context.Context, i *app.Instance) (*app.Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	installation, ok := s.installations[i.Installation.String()]
	if !ok {
		return nil, app.ErrInstallationNotFound
	}
	held := 0
	for _, other := range s.instances {
		if other.Installation == i.Installation {
			held++
		}
	}
	if err := s.apps[installation.App.String()].Instances.Admit(held); err != nil {
		return nil, err
	}
	if _, ok := s.instances[i.GRN.String()]; ok {
		return nil, errorx.New(errorx.KindAlreadyExists, "instance already exists")
	}
	stored := *i
	s.instances[i.GRN.String()] = &stored
	answered := stored
	return &answered, nil
}

func (s *fakeAppStore) GetInstance(_ context.Context, g grn.GRN) (*app.Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.instances[g.String()]
	if !ok {
		return nil, app.ErrInstanceNotFound
	}
	answered := *i
	return &answered, nil
}

// LastContact answers the contact contact recorded for g.
func (s *fakeAppStore) LastContact(_ context.Context, g grn.GRN) (*time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contactReads++
	at, ok := s.contacts[g.String()]
	if !ok {
		return nil, nil
	}
	return &at, nil
}

func (s *fakeAppStore) LastContacts(_ context.Context, gs []grn.GRN) (map[grn.GRN]time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contactReads++
	found := map[grn.GRN]time.Time{}
	for _, g := range gs {
		if at, ok := s.contacts[g.String()]; ok {
			found[g] = at
		}
	}
	return found, nil
}

// contact records at as g's last contact, as a resolved token does.
func (s *fakeAppStore) contact(g grn.GRN, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.contacts == nil {
		s.contacts = map[string]time.Time{}
	}
	s.contacts[g.String()] = at
}

func (s *fakeAppStore) ListInstances(_ context.Context, installation grn.GRN) ([]*app.Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*app.Instance
	for _, i := range s.instances {
		if i.Installation == installation {
			answered := *i
			out = append(out, &answered)
		}
	}
	slices.SortFunc(out, func(a, b *app.Instance) int { return strings.Compare(a.GRN.String(), b.GRN.String()) })
	return out, nil
}

func (s *fakeAppStore) UpdateInstance(_ context.Context, g grn.GRN, patch app.DetailsPatch) (*app.Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.instances[g.String()]
	if !ok {
		return nil, app.ErrInstanceNotFound
	}
	if n := patch.Name(); n != nil {
		i.Name = *n
	}
	if d := patch.Description(); d != nil {
		i.Description = *d
	}
	if k := patch.Kind(); k != nil {
		i.Kind = *k
	}
	answered := *i
	return &answered, nil
}

func (s *fakeAppStore) DeleteInstance(_ context.Context, g grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.instances[g.String()]; !ok {
		return app.ErrInstanceNotFound
	}
	delete(s.instances, g.String())
	return nil
}

// fakeInstanceCredentials holds the browser half of an instance's
// credentials in memory: the registration token's hash, and keys a
// test places. The machine half is left to the embedded interface,
// which no browser route calls.
type fakeInstanceCredentials struct {
	app.CredentialStore
	records *fakeAppStore
	mu      sync.Mutex
	tokens  map[string]string
	keys    map[string][]app.Key
}

func newFakeInstanceCredentials(records *fakeAppStore) *fakeInstanceCredentials {
	return &fakeInstanceCredentials{records: records, tokens: map[string]string{}, keys: map[string][]app.Key{}}
}

func (s *fakeInstanceCredentials) IssueRegistrationToken(ctx context.Context, g grn.GRN, hash string, ttl time.Duration) (time.Time, error) {
	if _, err := s.records.GetInstance(ctx, g); err != nil {
		return time.Time{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[g.String()] = hash
	return time.Now().Add(ttl).UTC(), nil
}

// place holds key on the instance g names.
func (s *fakeInstanceCredentials) place(g string, key app.Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[g] = append(s.keys[g], key)
}

// tokenHash is the registration token hash held for the instance g
// names.
func (s *fakeInstanceCredentials) tokenHash(g string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokens[g]
}

func (s *fakeInstanceCredentials) RegistrationTokenLive(_ context.Context, g grn.GRN, hash string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokens[g.String()] == hash, nil
}

func (s *fakeInstanceCredentials) ListKeys(ctx context.Context, g grn.GRN) ([]app.Key, error) {
	if _, err := s.records.GetInstance(ctx, g); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.keys[g.String()]), nil
}

func (s *fakeInstanceCredentials) RevokeKey(_ context.Context, g grn.GRN, kid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, k := range s.keys[g.String()] {
		if k.KID == kid {
			if k.State != app.KeyStateRevoked {
				now := time.Now().UTC()
				s.keys[g.String()][i].State, s.keys[g.String()][i].RevokedAt = app.KeyStateRevoked, &now
			}
			return nil
		}
	}
	return app.ErrKeyNotFound
}

type fakeOperatorStore struct {
	operator.Store
	mu        sync.Mutex
	operators map[string]*operator.Operator
	// keys holds each operator's keys by GRN, and issuances the
	// rotation each issuance was asked under.
	keys      map[string][]operator.Key
	issuances []operator.KeyRotation
}

func newFakeOperatorStore() *fakeOperatorStore {
	return &fakeOperatorStore{
		operators: map[string]*operator.Operator{},
		keys:      map[string][]operator.Key{},
	}
}

// IssueKey applies the rotation as the real store does, over keys
// held in memory: first refuses any key ever issued, withdrawn or not,
// planned a third live one, and immediate withdraws every live one
// before recording the new key.
func (s *fakeOperatorStore) IssueKey(_ context.Context, k *operator.IssuedKey, rotation operator.KeyRotation) (operator.Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := k.Operator().String()
	if _, ok := s.operators[g]; !ok {
		return operator.Key{}, operator.ErrOperatorNotFound
	}
	s.issuances = append(s.issuances, rotation)
	live := 0
	for _, held := range s.keys[g] {
		if held.State != operator.KeyStateRevoked {
			live++
		}
	}
	switch rotation {
	case operator.KeyRotationFirst:
		if len(s.keys[g]) > 0 {
			return operator.Key{}, operator.ErrOperatorWasKeyed
		}
	case operator.KeyRotationPlanned:
		if live >= operator.LiveKeysPerOperator {
			return operator.Key{}, operator.ErrKeyLimit
		}
		for i := range s.keys[g] {
			if s.keys[g][i].State == operator.KeyStateActive {
				s.keys[g][i].State = operator.KeyStateRetiring
			}
		}
	case operator.KeyRotationImmediate:
		for i := range s.keys[g] {
			s.keys[g][i].State = operator.KeyStateRevoked
		}
	}
	jwk, err := k.PublicJWK()
	if err != nil {
		return operator.Key{}, err
	}
	public, err := operator.ParsePublicJWK(jwk, k.KID())
	if err != nil {
		return operator.Key{}, err
	}
	key := operator.Key{ID: int64(len(s.issuances)), Operator: k.Operator(), KID: k.KID(),
		Algorithm: operator.KeyAlgorithm, Public: public, IssuedBy: k.IssuedBy(), IssuedAt: k.IssuedAt(),
		State: operator.KeyStateActive}
	s.keys[g] = append(s.keys[g], key)
	return key, nil
}

func (s *fakeOperatorStore) ListKeys(_ context.Context, g grn.GRN) ([]operator.Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.operators[g.String()]; !ok {
		return nil, operator.ErrOperatorNotFound
	}
	return append([]operator.Key(nil), s.keys[g.String()]...), nil
}

func (s *fakeOperatorStore) RevokeKey(_ context.Context, g grn.GRN, kid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, held := range s.keys[g.String()] {
		if held.KID == kid {
			s.keys[g.String()][i].State = operator.KeyStateRevoked
			return nil
		}
	}
	return operator.ErrKeyNotFound
}

// Register writes the record, as the statement does, and answers the
// operator it stored. The real store reads that back inside the same
// transaction; this one answers the operator it stored.
func (s *fakeOperatorStore) Register(_ context.Context, o *operator.Operator) (*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.operators[o.GRN.String()]; ok {
		return nil, operator.ErrOperatorAlreadyRegistered
	}
	s.operators[o.GRN.String()] = o
	return o, nil
}

// RegisterPair records both or neither, as the transaction does.
func (s *fakeOperatorStore) RegisterPair(_ context.Context, manager, control *operator.Operator) (*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range []*operator.Operator{manager, control} {
		if _, ok := s.operators[o.GRN.String()]; ok {
			return nil, operator.ErrOperatorAlreadyRegistered
		}
	}
	s.operators[manager.GRN.String()] = manager
	s.operators[control.GRN.String()] = control
	return manager, nil
}

// SetManager sets a record's manager once, refusing as the store does
// a record that names one and a manager that is not registered or is
// itself a control service.
func (s *fakeOperatorStore) SetManager(_ context.Context, g, manager grn.GRN) (*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.operators[g.String()]
	if !ok {
		return nil, operator.ErrOperatorNotFound
	}
	if o.Manager != nil {
		return nil, operator.ErrManagerAlreadySet
	}
	m, ok := s.operators[manager.String()]
	if !ok {
		return nil, operator.ErrManagerNotRegistered
	}
	if m.Manager != nil {
		return nil, operator.ErrManagerIsControlService
	}
	linked := *o
	linked.Manager = &manager
	s.operators[g.String()] = &linked
	return &linked, nil
}

// Delete removes the record, as the statement does.
func (s *fakeOperatorStore) Delete(_ context.Context, g grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.operators[g.String()]; !ok {
		return operator.ErrOperatorNotFound
	}
	delete(s.operators, g.String())
	return nil
}

// UpdateDetails replaces the record with one carrying the patched
// details, keeping what the patch left out. It touches no token, as
// the statement touches no other table.
func (s *fakeOperatorStore) UpdateDetails(_ context.Context, g grn.GRN, patch operator.DetailsPatch) (*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.operators[g.String()]
	if !ok {
		return nil, operator.ErrOperatorNotFound
	}
	name, description := o.Name, o.Description
	if n := patch.Name(); n != nil {
		name = *n
	}
	if d := patch.Description(); d != nil {
		description = *d
	}
	merged, err := operator.NewDetailsPatch(&name, &description)
	if err != nil {
		return nil, err
	}
	updated, err := operator.New(o.Organization, g.Identifier, o.RegisteredBy, merged)
	if err != nil {
		return nil, err
	}
	updated.ControlEndpoint = o.ControlEndpoint
	s.operators[g.String()] = updated
	return updated, nil
}

// SetControlEndpoint replaces the endpoint on a copy of the record,
// leaving everything else as it stands.
func (s *fakeOperatorStore) SetControlEndpoint(_ context.Context, g grn.GRN, endpoint *operator.ControlEndpoint) (*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.operators[g.String()]
	if !ok {
		return nil, operator.ErrOperatorNotFound
	}
	updated := *o
	updated.ControlEndpoint = endpoint
	s.operators[g.String()] = &updated
	return &updated, nil
}

func (s *fakeOperatorStore) Get(_ context.Context, g grn.GRN) (*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.operators[g.String()]
	if !ok {
		return nil, operator.ErrOperatorNotFound
	}
	return o, nil
}

func (s *fakeOperatorStore) ListByOrg(_ context.Context, orgGRN grn.GRN) ([]*operator.Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*operator.Operator{}
	for _, o := range s.operators {
		if o.Organization == orgGRN {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b *operator.Operator) int {
		return strings.Compare(a.GRN.String(), b.GRN.String())
	})
	return out, nil
}

// CountOrgContents counts what this fake holds for the organization.
// It counts the same maps the List methods read, so a test that writes
// rows through the fake and then previews sees its own writes.
func (s *fakeOrgStore) CountOrgContents(_ context.Context, orgGRN grn.GRN) (org.Contents, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c org.Contents
	for _, gr := range s.groups {
		if gr.Organization == orgGRN {
			c.Groups++
		}
	}
	for _, p := range s.projects {
		if p.Organization == orgGRN {
			c.Projects++
		}
	}
	for _, m := range s.members {
		if m.Organization == orgGRN {
			c.Members++
		}
	}
	for _, inv := range s.invitations {
		if inv.Organization == orgGRN {
			c.Invitations++
		}
	}
	c.Installations, c.Instances = s.installations, s.instances
	return c, nil
}

// CountByOrg counts the organization's bots.
func (s *fakeBotStore) CountByOrg(_ context.Context, orgGRN grn.GRN) (bot.OrgCounts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c bot.OrgCounts
	for _, a := range s.bots {
		if a.Organization == orgGRN {
			c.Bots++
		}
	}
	return c, nil
}

// CountByOrg counts the organization's registered operators.
func (s *fakeOperatorStore) CountByOrg(_ context.Context, orgGRN grn.GRN) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, o := range s.operators {
		if o.Organization == orgGRN {
			n++
		}
	}
	return n, nil
}

// fakeDeclarations holds the declarations placed on each record in
// memory, and answers the browser routes' four calls as the Postgres
// store does: identifiers are global and never placed twice, and two
// live declarations of a record never name one object. The long poll
// is left to the embedded interface, which no browser route calls.
type fakeDeclarations struct {
	bot.DeclarationStore
	records      *fakeAppStore
	mu           sync.Mutex
	declarations map[string]*bot.Declaration
	// seq orders the declarations as last written.
	seq     int64
	written map[string]int64
	// botIDs are the identifiers the organization's bot records
	// hold, which no new declaration takes (ADR-0189).
	botIDs map[string]bool
	// looks are those kept, by the bot's GRN.
	looks map[string]botlook.Look
	// silent are the instances that cannot be told to delete anything.
	silent map[grn.GRN]bool
}

func newFakeDeclarations(records *fakeAppStore) *fakeDeclarations {
	return &fakeDeclarations{records: records, declarations: map[string]*bot.Declaration{}, written: map[string]int64{}, looks: map[string]botlook.Look{}}
}

func (s *fakeDeclarations) Declare(ctx context.Context, g grn.GRN, id string, object bot.DeclaredObject,
	admits ...func(json.RawMessage) error) (bot.Declaration, bool, error) {
	if _, err := s.records.GetInstance(ctx, g); err != nil {
		return bot.Declaration{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, exists := s.declarations[id]
	switch {
	case exists && d.Instance != g:
		return bot.Declaration{}, false, bot.ErrDeclarationTaken
	case exists && d.Tombstoned:
		return bot.Declaration{}, false, bot.ErrDeclarationTombstoned
	case !exists && s.botIDs[id]:
		return bot.Declaration{}, false, bot.ErrDeclarationTaken
	}
	for otherID, other := range s.declarations {
		if otherID != id && other.Instance == g && !other.Tombstoned && other.Object.Kind() == object.Kind() &&
			other.Object.Namespace() == object.Namespace() && other.Object.Name() == object.Name() {
			return bot.Declaration{}, false, bot.ErrDeclaredObjectTaken
		}
	}
	var held json.RawMessage
	if exists {
		held = d.Object.JSON()
	}
	for _, admit := range admits {
		if err := admit(held); err != nil {
			return bot.Declaration{}, false, err
		}
	}
	now := time.Now().UTC()
	if !exists {
		d = &bot.Declaration{ID: id, Instance: g, CreatedAt: now}
		s.declarations[id] = d
	}
	d.Generation++
	d.Object = object
	d.UpdatedAt = now
	s.seq++
	s.written[id] = s.seq
	return *d, !exists, nil
}

func (s *fakeDeclarations) Tombstone(_ context.Context, g grn.GRN, id string) (bot.Declaration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.declarations[id]
	if !ok || d.Instance != g || d.Tombstoned {
		return bot.Declaration{}, bot.ErrDeclarationNotFound
	}
	d.Tombstoned = true
	d.Generation++
	d.Object = bot.DeclaredObject{}
	s.seq++
	s.written[id] = s.seq
	return *d, nil
}

func (s *fakeDeclarations) TombstoneAll(ctx context.Context, g grn.GRN) error {
	live, err := s.ListDeclarations(ctx, g)
	if err != nil {
		return err
	}
	for _, d := range live {
		if _, err := s.Tombstone(ctx, g, d.ID); err != nil {
			return err
		}
	}
	return nil
}

// PlacesRunning answers each instance that holds a live declaration: one
// deletes what it is told to at once, but for those s.silent names.
func (s *fakeDeclarations) PlacesRunning(_ context.Context, orgGRN grn.GRN) ([]bot.RunningPlace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	places := map[grn.GRN]*bot.RunningPlace{}
	for _, d := range s.declarations {
		if d.Tombstoned || d.Instance.Organization != orgGRN.Identifier {
			continue
		}
		if places[d.Instance] == nil {
			places[d.Instance] = &bot.RunningPlace{Instance: d.Instance, Name: d.Instance.Identifier, Declared: true, Reachable: !s.silent[d.Instance]}
		}
		places[d.Instance].Bots++
	}
	out := []bot.RunningPlace{}
	for _, p := range places {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b bot.RunningPlace) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *fakeDeclarations) PlaceOfDeclaredBot(_ context.Context, orgGRN, g grn.GRN) (grn.GRN, error) {
	d, ok := s.declarations[g.Identifier]
	if !ok || d.Tombstoned || s.records.instances[d.Instance.String()].Organization != orgGRN {
		return grn.GRN{}, bot.ErrDeclarationNotFound
	}
	return d.Instance, nil
}

func (s *fakeDeclarations) SetDeclaredBotLook(_ context.Context, _, g grn.GRN, look botlook.Look) error {
	s.looks[g.String()] = look
	return nil
}

func (s *fakeDeclarations) GetDeclaration(_ context.Context, g grn.GRN, id string) (bot.Declaration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.declarations[id]
	if !ok || d.Instance != g || d.Tombstoned {
		return bot.Declaration{}, bot.ErrDeclarationNotFound
	}
	return *d, nil
}

func (s *fakeDeclarations) ListDeclarations(ctx context.Context, g grn.GRN) ([]bot.Declaration, error) {
	if _, err := s.records.GetInstance(ctx, g); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []bot.Declaration
	for _, d := range s.declarations {
		if d.Instance == g && !d.Tombstoned {
			out = append(out, *d)
		}
	}
	slices.SortFunc(out, func(a, b bot.Declaration) int { return int(s.written[a.ID] - s.written[b.ID]) })
	return out, nil
}

// fakeReports is bot.ReportStore holding what each record's tests
// put there.
type fakeReports struct {
	bot.ReportStore
	records *fakeAppStore
	kept    map[string]bot.KeptReport
}

func (s *fakeReports) LatestReport(ctx context.Context, g grn.GRN) (bot.KeptReport, error) {
	if _, err := s.records.GetInstance(ctx, g); err != nil {
		return bot.KeptReport{}, err
	}
	kept, ok := s.kept[g.String()]
	if !ok {
		return bot.KeptReport{Instance: g}, nil
	}
	return kept, nil
}

func newFakeReports(records *fakeAppStore) *fakeReports {
	return &fakeReports{records: records, kept: map[string]bot.KeptReport{}}
}

// fakePolicies is the policy relay as far as an install, an uninstall
// and bot hosting write through it: the policies created, activated
// and deleted, each by its identifier, and the purges asked. A second
// creation under one identifier is refused as the service refuses
// it. failAt, from 1, fails that creation, standing for a refusal of
// the policy service, and purgeFailAt that purge. A call on a context
// already done fails as the client's does. Any other method panics on
// the nil interface.
type fakePolicies struct {
	policyrelay.Service
	mu sync.Mutex
	// naming is what Naming answers, whoever is asked about.
	naming []policyrelay.Named
	// namingOf is what Naming answers beside naming, about one entity.
	namingOf map[grn.GRN][]policyrelay.Named
	// guarded is whether a guardrail may be on who is asked about.
	guarded bool
	// created holds each policy's write and body; active the
	// identifiers activated.
	created map[string]policyrelay.Body
	writers map[string]grn.GRN
	active  []string
	purges  []policyrelay.Purge
	failAt  int
	creates int
	// onFail runs where a creation fails, before it answers.
	onFail      func()
	activateErr error
	purgeFailAt int
	// named is each write and purge with the change it was part of.
	named []string
	// guardrail is what CheckMembership answers.
	guardrail error
}

// CheckMembership implements policyrelay.Service.
func (p *fakePolicies) CheckMembership(context.Context, policyrelay.Write, []policyfeed.Entry) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.guardrail
}

func (p *fakePolicies) Create(ctx context.Context, w policyrelay.Write, _ string, body policyrelay.Body) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return errorx.Wrap(err, "policy service", errorx.KindUnavailable)
	}
	p.creates++
	if p.creates == p.failAt {
		if p.onFail != nil {
			p.onFail()
		}
		return errorx.New(errorx.KindUnavailable, "policy service unavailable")
	}
	if p.created == nil {
		p.created, p.writers = map[string]policyrelay.Body{}, map[string]grn.GRN{}
	}
	if _, ok := p.created[w.ID]; ok {
		return errorx.New(errorx.KindAlreadyExists, "policy already exists")
	}
	p.created[w.ID], p.writers[w.ID] = body, w.Writer
	p.named = append(p.named, "create "+w.Change)
	return nil
}

func (p *fakePolicies) Delete(ctx context.Context, w policyrelay.Write) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return errorx.Wrap(err, "policy service", errorx.KindUnavailable)
	}
	if _, ok := p.created[w.ID]; !ok {
		return errorx.New(errorx.KindNotFound, "policy not found")
	}
	delete(p.created, w.ID)
	p.active = slices.DeleteFunc(p.active, func(id string) bool { return id == w.ID })
	p.named = append(p.named, "delete "+w.Change)
	return nil
}

func (p *fakePolicies) Activate(ctx context.Context, w policyrelay.Write) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return errorx.Wrap(err, "policy service", errorx.KindUnavailable)
	}
	p.active = append(p.active, w.ID)
	p.named = append(p.named, "activate "+w.Change)
	if p.activateErr != nil {
		return p.activateErr
	}
	return nil
}

// Purge removes every policy whose text names one of the entities,
// under the prefix where one is given, as the service's purge does,
// and answers the identifiers it removed.
func (p *fakePolicies) Purge(ctx context.Context, purge policyrelay.Purge) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, errorx.Wrap(err, "policy service", errorx.KindUnavailable)
	}
	p.purges = append(p.purges, purge)
	p.named = append(p.named, "purge "+purge.Change)
	if len(p.purges) == p.purgeFailAt {
		return nil, errorx.New(errorx.KindUnavailable, "policy service unavailable")
	}
	var removed []string
	for id, body := range p.created {
		if !strings.HasPrefix(id, purge.Within) {
			continue
		}
		for _, g := range purge.Entities {
			if strings.Contains(body.Text, `"`+g.String()+`"`) {
				removed = append(removed, id)
				delete(p.created, id)
				break
			}
		}
	}
	return removed, nil
}

// List answers none: a test that counts policies brings its own.
func (p *fakePolicies) List(context.Context, grn.GRN, grn.GRN) ([]policyrelay.Policy, error) {
	return nil, nil
}

// isActive reports whether the policy id names stands and was
// activated.
func (p *fakePolicies) Naming(
	_ context.Context, _, entity grn.GRN, _ ...grn.GRN,
) ([]policyrelay.Named, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append(slices.Clone(p.naming), p.namingOf[entity]...), p.guarded, nil
}

func (p *fakePolicies) isActive(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, held := p.created[id]
	return held && slices.Contains(p.active, id)
}

// held answers the identifiers of the policies that stand, sorted.
func (p *fakePolicies) held() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := make([]string, 0, len(p.created))
	for id := range p.created {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// fakeBotTokens is the bot domain's token store as a withdrawal of bot
// hosting reaches it: it records each installation revoked. Any other
// method panics on the nil interface.
type fakeBotTokens struct {
	bot.BotTokenStore
	mu      sync.Mutex
	revoked []grn.GRN
	// fails is what a revocation answers.
	fails error
}

func (s *fakeBotTokens) RevokeInstallationBotTokens(_ context.Context, installation grn.GRN) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked = append(s.revoked, installation)
	return s.fails
}
