package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/grn"
)

// memoryRegistrations holds what the Postgres store holds, in the same
// terms, so the routes are held against the store's contract. The
// store's own tests hold the contract against Postgres.
type memoryRegistrations struct {
	// mu is held where a live stream asks about its bot while the test
	// ends it.
	mu          sync.Mutex
	bots        []registration.Bot
	mail        []registration.Mail
	credentials map[string]grn.GRN
	accesses    []registration.Access
	taken       map[string]bool
	// declared are the bots a cluster of the organization runs, and
	// owners whom each send was marked as made for.
	declared map[grn.GRN]bool
	owners   []grn.GRN
	// souls are what each bot is told.
	souls map[grn.GRN]string
}

func (m *memoryRegistrations) tell(g grn.GRN, soul string) {
	if m.souls == nil {
		m.souls = map[grn.GRN]string{}
	}
	m.souls[g] = soul
}

func (m *memoryRegistrations) Soul(_ context.Context, g grn.GRN) (registration.Soul, error) {
	b, err := m.held(g)
	if err != nil {
		return registration.Soul{}, err
	}
	return registration.Soul{Text: m.souls[g], Version: b.SoulVersion}, nil
}

func (m *memoryRegistrations) find(g grn.GRN) *registration.Bot {
	for i := range m.bots {
		if m.bots[i].GRN == g {
			return &m.bots[i]
		}
	}
	return nil
}

// held is the registration, or nothing: who may act on it is the
// policy's to decide, not the store's (ADR-0351).
func (m *memoryRegistrations) held(g grn.GRN) (*registration.Bot, error) {
	b := m.find(g)
	if b == nil {
		return nil, registration.ErrBotNotFound
	}
	return b, nil
}

func (m *memoryRegistrations) add(o, owner grn.GRN, b registration.Bot) registration.Bot {
	b.GRN = registration.NewBotGRN(o, "reg-"+strconv.Itoa(len(m.bots)+1))
	b.Organization, b.Owner, b.OwnerName = o, owner, "Owner"
	b.CreatedAt = time.Unix(0, 0).UTC()
	b.Seat = strings.Replace(b.GRN.String(), "/iam/bot/reg-", "/iam/seat/", 1)
	m.bots = append(m.bots, b)
	return b
}

func (m *memoryRegistrations) Request(_ context.Context, o, owner grn.GRN, offer registration.Offer) (registration.Bot, error) {
	b := m.add(o, owner, registration.Bot{
		Name: offer.Name, State: registration.StateRequested,
		Isolation: offer.Isolation, SoulVersion: 1,
	})
	m.tell(b.GRN, offer.Soul)
	return b, nil
}

func (m *memoryRegistrations) ReviseSoul(_ context.Context, g grn.GRN, soul string) (registration.Bot, error) {
	b, err := m.held(g)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested {
		return registration.Bot{}, registration.ErrWrongState
	}
	m.tell(g, soul)
	b.SoulVersion++
	return *b, nil
}

func (m *memoryRegistrations) Approve(_ context.Context, g grn.GRN, version int) (registration.Bot, error) {
	b := m.find(g)
	switch {
	case b == nil:
		return registration.Bot{}, registration.ErrBotNotFound
	case b.State != registration.StateRequested:
		return registration.Bot{}, registration.ErrWrongState
	case b.SoulVersion != version:
		return registration.Bot{}, registration.ErrSoulChanged
	}
	b.State, b.DecidedAt = registration.StateActive, time.Unix(1, 0).UTC()
	return *b, nil
}

func (m *memoryRegistrations) SetIsolation(_ context.Context, g grn.GRN, i registration.Isolation) (registration.Bot, error) {
	b, err := m.held(g)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested && b.State != registration.StateActive {
		return registration.Bot{}, registration.ErrWrongState
	}
	m.placed(b, b.Isolation != i)
	b.Isolation = i
	return *b, nil
}

func (m *memoryRegistrations) SetAI(_ context.Context, g grn.GRN, a registration.AI) (registration.Bot, error) {
	b, err := m.held(g)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested && b.State != registration.StateActive {
		return registration.Bot{}, registration.ErrWrongState
	}
	b.AI = &registration.ToldAI{AI: a, At: time.Unix(2, 0).UTC()}
	return *b, nil
}

func (m *memoryRegistrations) SetLook(_ context.Context, g grn.GRN, look botlook.Look) (registration.Bot, error) {
	b, err := m.held(g)
	if err != nil {
		return registration.Bot{}, err
	}
	if b.State != registration.StateRequested && b.State != registration.StateActive {
		return registration.Bot{}, registration.ErrWrongState
	}
	b.Look = look
	return *b, nil
}

// placed does what the store does for a change of place: an active
// bot's change is stamped, a requested one raises the version read.
func (m *memoryRegistrations) placed(b *registration.Bot, changed bool) {
	if !changed {
		return
	}
	switch b.State {
	case registration.StateActive:
		b.PlaceChangedAt = time.Unix(3, 0).UTC()
	case registration.StateRequested:
		b.SoulVersion++
	}
}

func (m *memoryRegistrations) End(_ context.Context, g grn.GRN) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.find(g)
	if b == nil {
		return registration.ErrBotNotFound
	}
	if b.State != registration.StateEnded {
		b.State, b.EndedAt = registration.StateEnded, time.Unix(2, 0).UTC()
	}
	for hash, held := range m.credentials {
		if held == g {
			delete(m.credentials, hash)
		}
	}
	return nil
}

func (m *memoryRegistrations) ListActive(_ context.Context, o grn.GRN) ([]registration.Bot, error) {
	var out []registration.Bot
	for _, b := range m.bots {
		if b.Organization == o && b.State == registration.StateActive {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryRegistrations) ListAll(_ context.Context, o grn.GRN) ([]registration.Bot, error) {
	var out []registration.Bot
	for _, b := range m.bots {
		if b.Organization == o {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryRegistrations) Get(_ context.Context, g grn.GRN) (*registration.Bot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b := m.find(g); b != nil {
		c := *b
		return &c, nil
	}
	return nil, registration.ErrBotNotFound
}

func (m *memoryRegistrations) InSeat(_ context.Context, seat grn.GRN) (grn.GRN, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.bots {
		if b.Seat == seat.String() && b.State == registration.StateActive {
			return b.GRN, nil
		}
	}
	return grn.GRN{}, registration.ErrBotNotFound
}

// MemoryOwner names whom the registration does: the store keeps it apart
// from the registration, which the integration suite holds.
func (m *memoryRegistrations) MemoryOwner(ctx context.Context, g grn.GRN) (grn.GRN, error) {
	b, err := m.Get(ctx, g)
	if err != nil {
		return grn.GRN{}, err
	}
	return b.Owner, nil
}

func (m *memoryRegistrations) Memories(_ context.Context, person grn.GRN) ([]registration.Remembering, error) {
	var out []registration.Remembering
	for _, b := range m.bots {
		if b.Owner == person {
			out = append(out, registration.Remembering{Bot: b.GRN, Name: b.Name, Organization: b.Organization})
		}
	}
	return out, nil
}

func (m *memoryRegistrations) Send(ctx context.Context, g, person grn.GRN, body string) (registration.Mail, error) {
	if b := m.find(g); b == nil && !m.declared[g] {
		return registration.Mail{}, registration.ErrBotNotFound
	} else if b != nil && b.State != registration.StateActive {
		return registration.Mail{}, registration.ErrNotActive
	}
	m.owners = append(m.owners, audit.OwnerFrom(ctx))
	mail := registration.Mail{
		ID: "m" + strconv.Itoa(len(m.mail)+1), Bot: g, Person: person, Direction: registration.DirectionIn,
		Body: body, CreatedAt: time.Unix(0, 0).UTC(),
	}
	m.mail = append(m.mail, mail)
	return mail, nil
}

// follows says whether an entry comes after the one c names, in a list
// that begins with the oldest.
func follows(at time.Time, id string, c listfilter.Cursor) bool {
	then, err := c.Time()
	return err != nil || at.After(then) || at.Equal(then) && id > c.ID
}

func (m *memoryRegistrations) Waiting(_ context.Context, g grn.GRN, f listfilter.Filter) ([]registration.Mail, error) {
	var out []registration.Mail
	for _, x := range m.mail {
		if x.Bot == g && x.Direction == registration.DirectionIn && !m.taken[x.ID] && len(out) < f.Limit && follows(x.CreatedAt, x.ID, f.After) {
			out = append(out, x)
		}
	}
	return out, nil
}

func (m *memoryRegistrations) Take(_ context.Context, g grn.GRN, id string) error {
	for _, x := range m.mail {
		if x.ID == id && x.Bot == g && x.Direction == registration.DirectionIn {
			if m.taken == nil {
				m.taken = map[string]bool{}
			}
			m.taken[id] = true
			return nil
		}
	}
	return registration.ErrMailNotFound
}

func (m *memoryRegistrations) Held(_ context.Context, g grn.GRN, id string) (registration.Mail, error) {
	for _, x := range m.mail {
		if x.ID == id && x.Bot == g && x.Direction == registration.DirectionIn {
			return x, nil
		}
	}
	return registration.Mail{}, registration.ErrMailNotFound
}

func (m *memoryRegistrations) Reply(_ context.Context, g grn.GRN, id, body string) (registration.Mail, error) {
	for _, x := range m.mail {
		if x.ID == id && x.Bot == g && x.Direction == registration.DirectionIn {
			for _, y := range m.mail {
				if y.InReplyTo == id {
					return registration.Mail{}, registration.ErrAnswered
				}
			}
			reply := registration.Mail{
				ID: "m" + strconv.Itoa(len(m.mail)+1), Bot: g, Person: x.Person, Direction: registration.DirectionOut,
				Body: body, InReplyTo: id, CreatedAt: time.Unix(0, 0).UTC(),
			}
			if x.Person.ServiceType == registration.ServiceType {
				reply.Bot, reply.Person, reply.Direction = x.Person, g, registration.DirectionIn
			}
			m.mail = append(m.mail, reply)
			return reply, nil
		}
	}
	return registration.Mail{}, registration.ErrMailNotFound
}

func (m *memoryRegistrations) IssueCredential(_ context.Context, g grn.GRN, hash string) error {
	b, err := m.held(g)
	if err != nil {
		return err
	}
	if b.State != registration.StateActive {
		return registration.ErrNotActive
	}
	if m.credentials == nil {
		m.credentials = map[string]grn.GRN{}
	}
	for old, held := range m.credentials {
		if held == g {
			delete(m.credentials, old)
			m.accesses = append(m.accesses, registration.Access{
				ID: "a" + strconv.Itoa(len(m.accesses)+1), Bot: g, Actor: registration.ActorOwner,
				Target: registration.TargetCredential, OpenedAt: time.Now().UTC(), RecordedAt: time.Now().UTC(),
			})
		}
	}
	m.credentials[hash] = g
	return nil
}

func (m *memoryRegistrations) Authenticate(_ context.Context, hash string) (grn.GRN, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.credentials[hash]
	if b := m.find(g); !ok || b == nil || b.State != registration.StateActive {
		return grn.GRN{}, registration.ErrCredentialInvalid
	}
	return g, nil
}

func (m *memoryRegistrations) RecordAccess(_ context.Context, g grn.GRN, actor registration.Actor, target registration.Target, openedAt time.Time) (registration.Access, error) {
	b := m.find(g)
	if b == nil {
		return registration.Access{}, registration.ErrBotNotFound
	}
	if b.State != registration.StateActive {
		return registration.Access{}, registration.ErrNotActive
	}
	a := registration.Access{
		ID: "a" + strconv.Itoa(len(m.accesses)+1), Bot: g, Actor: actor, Target: target,
		OpenedAt: openedAt.UTC(), RecordedAt: time.Unix(4, 0).UTC(),
	}
	m.accesses = append(m.accesses, a)
	return a, nil
}

// openedBefore is the stores' newest-first cursor over entries: older
// by time, and at the same instant by id in the order the store reads
// them. The zero cursor is the start.
func openedBefore(a registration.Access, after listfilter.Cursor, idAfter bool) bool {
	if after.IsZero() {
		return true
	}
	before, err := after.Time()
	if err != nil {
		return false
	}
	if !a.OpenedAt.Equal(before) {
		return a.OpenedAt.Before(before)
	}
	return (idAfter && a.ID > after.ID) || (!idAfter && a.ID < after.ID)
}

func (m *memoryRegistrations) Accesses(_ context.Context, g grn.GRN, f listfilter.Filter) ([]registration.Access, error) {
	if _, err := pgxtype.BeforeTime(f.After); err != nil {
		return nil, err
	}
	var out []registration.Access
	for i := len(m.accesses) - 1; i >= 0; i-- {
		if a := m.accesses[i]; a.Bot == g && openedBefore(a, f.After, true) && len(out) < f.Limit {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *memoryRegistrations) OrgAccesses(_ context.Context, o grn.GRN, f listfilter.Filter) ([]registration.OrgAccess, error) {
	if _, err := pgxtype.BeforeTime(f.After); err != nil {
		return nil, err
	}
	var out []registration.OrgAccess
	for i := len(m.accesses) - 1; i >= 0; i-- {
		a := m.accesses[i]
		b := m.find(a.Bot)
		if b != nil && b.Organization == o && openedBefore(a, f.After, false) && len(out) < f.Limit {
			out = append(out, registration.OrgAccess{Access: a, BotName: b.Name})
		}
	}
	return out, nil
}

func (m *memoryRegistrations) Replies(_ context.Context, person grn.GRN, _ listfilter.Filter) ([]registration.Mail, error) {
	var out []registration.Mail
	for _, x := range m.mail {
		if x.Direction == registration.DirectionOut && x.Person == person {
			out = append(out, x)
		}
	}
	return out, nil
}

// registrationFixture is an organization with an administrator who may
// register bots, a member who owns one, and another member.
type registrationFixture struct {
	*fixture
	store          *memoryRegistrations
	switches       *memoryBotRecords
	allowed        map[permission]bool
	slug           string
	admin, member  *http.Cookie
	reader, nobody *http.Cookie
	// probe, where set, answers the questions nobody acts on.
	probe func(policydecision.Question) bool
	// grants, when set, allows a question beyond allowed and the owner
	// role: a fixture built on this one grants through it.
	grants func(policydecision.Question) bool
	// fault, when set, is what the service answers in place of a
	// decision.
	fault error
	// faultOn fails the questions asked of one resource alone.
	faultOn map[grn.GRN]error
	// pairs has a question with an actor allowed only where both are, as
	// the policy service answers one (ADR-0374 decision 4).
	pairs bool
}

func newRegistrationFixture(t *testing.T) *registrationFixture {
	t.Helper()
	f := newFixture(t)
	store := &memoryRegistrations{}
	switches := &memoryBotRecords{}
	f.server.WithRegistrations(store).WithBotRecords(switches, nil)
	admin := f.sessionCookieFor(t, "admin-sub", "Admin")
	slug := createOrg(t, f, admin, "acme")
	for _, sub := range []string{"member-sub", "reader-sub"} {
		require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRNOf(slug), userGRNOf(sub), org.RoleMember)))
	}
	allowed := map[permission]bool{
		{userGRNOf("admin-sub"), org.ActionBotRead}: true, {userGRNOf("admin-sub"), org.ActionBotRegister}: true,
		{userGRNOf("member-sub"), org.ActionBotRead}: true, {userGRNOf("reader-sub"), org.ActionBotRead}: true,
	}
	r := &registrationFixture{
		fixture: f, store: store, switches: switches, allowed: allowed, slug: slug, admin: admin,
		member: f.sessionCookieFor(t, "member-sub", "Member"),
		reader: f.sessionCookieFor(t, "reader-sub", "Reader"),
		nobody: f.sessionCookieFor(t, "nobody-sub", "Nobody"),
	}
	f.answers(func(q policydecision.Question) (bool, error) {
		if r.fault != nil {
			return false, r.fault
		}
		if err := r.faultOn[q.Resource]; err != nil {
			return false, err
		}
		if q.Probe && r.probe != nil {
			return r.probe(q), nil
		}
		if r.ownerRole(q) || (r.grants != nil && r.grants(q)) {
			return true, nil
		}
		if r.pairs && !q.Actor.IsZero() && !allowed[permission{q.Actor, q.Action}] {
			return false, nil
		}
		return allowed[permission{q.Subject, q.Action}], nil
	})
	return r
}

// ownerActions are what the owner role on one bot holds of the actions
// these routes ask (ADR-0351).
var ownerActions = map[string]bool{
	org.ActionBotRegister: true, org.ActionBotPcHost: true, org.ActionBotWatch: true,
}

// ownerRole answers as the link the platform writes for a bot's owner
// does: one of ownerActions, asked of a bot the store holds, by the
// member who registered it. The registrations' Owner is read for that
// alone, as the platform's feed reads it to write the link.
func (f *registrationFixture) ownerRole(q policydecision.Question) bool {
	if !ownerActions[q.Action] {
		return false
	}
	b := f.store.find(q.Resource)
	return b != nil && b.Owner == q.Subject
}

func (f *registrationFixture) path(rest string) string { return "/orgs/" + f.slug + rest }

func (f *registrationFixture) botPath(b apigen.RegisteredBot, rest string) string {
	return f.path("/registered-bots/" + b.Grn[len("grn:"+f.slug+"/iam/bot/"):] + rest)
}

const offerBody = `{"name":"Reviewer","soul":"Reads pull requests.","isolation":"on_this_pc"}`

func (f *registrationFixture) request(t *testing.T, body string) apigen.RegisteredBot {
	t.Helper()
	rec := f.do(t, "POST", f.path("/registered-bots"), body, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.RegisteredBot](t, rec)
}

// TestRegistration_AnOwnerRequestsAndAnAdministratorAccepts holds the
// handshake the owner starts: the offer waits, both sides read the SOUL
// before acceptance, only an administrator accepts, what is accepted is
// the version that was read, and mail is refused until it is active.
func TestRegistration_AnOwnerRequestsAndAnAdministratorAccepts(t *testing.T) {
	f := newRegistrationFixture(t)

	bot := f.request(t, offerBody)
	assert.Equal(t, apigen.RegisteredBotStateRequested, bot.State)
	require.NotNil(t, bot.Soul)
	assert.Equal(t, "Reads pull requests.", *bot.Soul)
	require.NotNil(t, bot.Notice, "the organization is told its owner's PC runs it")
	assert.Contains(t, *bot.Notice, "runs on a member PC")

	assert.Empty(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.reader)).Bots,
		"a registration that is not active is not listed to members")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code,
		"mail to a registration that is not active is refused")

	for name, cookie := range map[string]*http.Cookie{"owner": f.member, "administrator": f.admin} {
		rec := f.do(t, "GET", f.botPath(bot, ""), "", cookie)
		require.Equal(t, http.StatusOK, rec.Code, name)
		got := decodeBody[apigen.RegisteredBot](t, rec)
		require.NotNil(t, got.Soul, name)
		assert.Equal(t, "Reads pull requests.", *got.Soul, "the %s reads the SOUL before acceptance", name)
	}
	assert.Equal(t, http.StatusGone, f.do(t, "GET", f.botPath(bot, ""), "", f.reader).Code, "another member does not")

	mine := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.member)).Bots
	assert.Len(t, mine, 1)
	assert.Empty(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.reader)).Bots,
		"a member reads only their own registrations")
	assert.Len(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.admin)).Bots, 1,
		"an administrator reads them all")
	assert.Nil(t, mine[0].Soul, "a list carries no SOUL")
	require.NotNil(t, mine[0].Seat, "the list says which seat the bot is written to at")
	assert.Contains(t, *mine[0].Seat, "/iam/seat/")

	revised := f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"Reads and answers."}`, f.member)
	require.Equal(t, http.StatusOK, revised.Code, revised.Body.String())
	require.NotNil(t, decodeBody[apigen.RegisteredBot](t, revised).SoulVersion)
	assert.Equal(t, 2, *decodeBody[apigen.RegisteredBot](t, revised).SoulVersion)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"x"}`, f.reader).Code)

	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":2}`, f.member).Code,
		"the owner cannot accept their own offer")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code,
		"an administrator who read the earlier SOUL does not accept the later one")
	rec := f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":2}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.RegisteredBotStateActive, decodeBody[apigen.RegisteredBot](t, rec).State)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"x"}`, f.member).Code,
		"the SOUL is not revised once accepted")
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":2}`, f.admin).Code, "nor accepted twice")

	listed := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.reader)).Bots
	require.Len(t, listed, 1)
	require.NotNil(t, listed[0].Notice, "every registered bot runs on its owner's PC")
	require.NotNil(t, listed[0].Isolation)
	assert.Equal(t, apigen.OnThisPc, *listed[0].Isolation)
	assert.Equal(t, "Owner", listed[0].Owner.Name, "the organization sees whose bot it is")
	assert.Nil(t, listed[0].Soul)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code)
}

// TestRegistration_ReadingOneNeverAnswersNotFoundOrEnded holds the two
// answers the desktop of 0.1.0 deletes its bot on out of the route: a
// live registration is read as before, everything else it would have
// answered is one 410, and only a caller who may read an ended
// registration is told it ended.
func TestRegistration_ReadingOneNeverAnswersNotFoundOrEnded(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)

	gone := func(path string, cookie *http.Cookie) map[string]any {
		t.Helper()
		rec := f.do(t, "GET", path, "", cookie)
		require.Equal(t, http.StatusGone, rec.Code, rec.Body.String())
		body := decodeBody[map[string]any](t, rec)
		assert.Equal(t, "app.update_needed", body["reason"])
		assert.NotEmpty(t, body["detail"])
		delete(body, "instance")
		return body
	}
	path := f.botPath(bot, "")
	missing := gone(f.path("/registered-bots/00000000-0000-4000-8000-000000000000"), f.admin)
	assert.NotContains(t, missing, "registration_state")

	assert.Equal(t, http.StatusOK, f.do(t, "GET", path, "", f.member).Code, "a requested one is read")
	assert.Equal(t, missing, gone(path, f.reader), "a refused caller is told what a missing one says")
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	assert.Equal(t, http.StatusOK, f.do(t, "GET", path, "", f.member).Code, "an active one is read")

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path, "", f.member).Code)
	for name, cookie := range map[string]*http.Cookie{"owner": f.member, "administrator": f.admin} {
		assert.Equal(t, "ended", gone(path, cookie)["registration_state"], name)
	}
	assert.Equal(t, missing, gone(path, f.reader), "another member")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", path, "", f.nobody).Code,
		"a person outside the organization is refused as before")
}

// TestRegistration_TheOrganizationNeitherInvitesNorAsks holds garam
// ADR-0335: the owner applies and an administrator accepts, and
// nothing lets the organization start a registration, ask a member to
// create a bot, or set where a registered bot runs.
func TestRegistration_TheOrganizationNeitherInvitesNorAsks(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	invite := `{"user":"` + userGRNOf("member-sub").String() + `","name":"Triage"}`

	for _, c := range []struct{ method, path, body string }{
		{"POST", f.path("/bot-registrations"), invite},
		{"POST", f.botPath(bot, "/answer"), offerBody},
		{"PUT", f.botPath(bot, "/runs-on"), `{"runsOn":"cluster"}`},
		{"POST", f.path("/bot-enrollments"), `{}`},
	} {
		code := f.do(t, c.method, c.path, c.body, f.admin).Code
		assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, code, "%s %s", c.method, c.path)
	}
	all := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.admin)).Bots
	require.Len(t, all, 1, "only the owner's application is there")
	assert.Equal(t, apigen.RegisteredBotStateRequested, all[0].State)
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.botPath(bot, ""), "", f.admin).Code,
		"and the administrator reads it as it was offered")
}

// TestRegistration_EndingKeepsTheRecordAndItsMail holds that ending sets
// a state and deletes nothing, that the owner or an administrator ends
// it and nobody else, and that an ended registration takes no mail.
func TestRegistration_EndingKeepsTheRecordAndItsMail(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	require.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code)

	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", f.botPath(bot, ""), "", f.reader).Code, "another member cannot end it")
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.admin).Code, "ending twice changes nothing")

	all := decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/bot-registrations"), "", f.admin)).Bots
	require.Len(t, all, 1, "the record stays")
	assert.Equal(t, apigen.RegisteredBotStateEnded, all[0].State)
	assert.NotNil(t, all[0].EndedAt)
	assert.Len(t, f.store.mail, 1, "and so does its mail")
	assert.Empty(t, decodeBody[apigen.RegisteredBotList](t, f.do(t, "GET", f.path("/registered-bots"), "", f.reader)).Bots)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"again"}`, f.reader).Code)
	assert.Len(t, f.store.mail, 1)
}

// TestRegistration_ApprovalAndEndWaitForTheBotAsAPrincipal holds
// ADR-0309 decision 2 at the API, with ADR-0351's links: a request, an
// acceptance and an end each answer once the policy service holds the
// bot as it now stands, its entity and its links: the owner's link a
// request adds, the worker link an approval adds, and the worker link
// an end removes with the bot's group and project memberships. A wait
// the service does not finish is 503 naming the organization, and the
// change is stored. The clear gate is the control: the same requests
// answer 201, 200 and 204.
func TestRegistration_ApprovalAndEndWaitForTheBotAsAPrincipal(t *testing.T) {
	f := newRegistrationFixture(t)
	gate := &recordingGate{}
	f.server.WithFeed(gate)
	botMarks := func(b apigen.RegisteredBot) []policyfeed.Entity {
		return []policyfeed.Entity{
			{Type: policyfeed.BotType, ID: b.Grn}, {Type: policyfeed.BotLinkType, ID: b.Grn},
		}
	}

	bot := f.request(t, offerBody)
	stuck := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, [][]policyfeed.Entity{botMarks(bot), botMarks(stuck), botMarks(bot), botMarks(bot)}, gate.marked)

	gate.err = policyfeed.ErrNotApplied
	unheard := f.do(t, "POST", f.path("/registered-bots"), offerBody, f.member)
	notApplied(t, unheard, orgGRNOf(f.slug))
	assert.Len(t, f.store.bots, 3, "the request is stored")
	notApplied(t, f.do(t, "POST", f.botPath(stuck, "/approval"), `{"soulVersion":1}`, f.admin), orgGRNOf(f.slug))
	assert.Equal(t, registration.StateActive, f.store.find(mustGRN(t, stuck.Grn)).State, "the approval is stored")
	notApplied(t, f.do(t, "DELETE", f.botPath(stuck, ""), "", f.member), orgGRNOf(f.slug))
	assert.Equal(t, registration.StateEnded, f.store.find(mustGRN(t, stuck.Grn)).State, "the end is stored")
}

// TestRegistration_IsolationIsShownAndNeverRefuses holds that the
// owner's desktop sets it and nothing is refused for it.
func TestRegistration_IsolationIsShownAndNeverRefuses(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)

	rec := f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"isolated"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, decodeBody[apigen.RegisteredBot](t, rec).Isolation)
	assert.Equal(t, apigen.Isolated, *decodeBody[apigen.RegisteredBot](t, rec).Isolation)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"isolated"}`, f.reader).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"strong"}`, f.member).Code)

	require.Equal(t, http.StatusOK, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"on_this_pc"}`, f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code,
		"a change of place after the administrator read is not accepted unread")
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":3}`, f.admin).Code,
		"a bot on this PC as read is accepted")
}

// TestRegistration_AIIsShownAsThePCsWord holds that the owner's PC
// tells which AI runs a bot, that it is shown with when garam was
// told, and that what the PC leaves out stays unknown.
func TestRegistration_AIIsShownAsThePCsWord(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	got := decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	assert.Nil(t, got.Ai, "nothing was told yet")

	rec := f.do(t, "PUT", f.botPath(bot, "/ai"), `{"engine":"claude-code","company":"Anthropic","model":"claude-opus-5-5"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	require.NotNil(t, got.Ai)
	require.NotNil(t, got.Ai.ReportedAt)
	assert.Equal(t, apigen.BotAIReportedByPC, got.Ai.ReportedBy)
	assert.Equal(t, "claude-code", got.Ai.Engine)
	assert.Equal(t, "claude-opus-5-5", *got.Ai.Model)

	rec = f.do(t, "PUT", f.botPath(bot, "/ai"), `{"engine":"codex"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decodeBody[apigen.RegisteredBot](t, rec)
	assert.Nil(t, got.Ai.Company, "what the body omits is not known")
	assert.Nil(t, got.Ai.Model)

	for name, body := range map[string]string{
		"no engine":       `{}`,
		"a long engine":   `{"engine":"` + strings.Repeat("e", 65) + `"}`,
		"a long model":    `{"engine":"codex","model":"` + strings.Repeat("m", 129) + `"}`,
		"an empty model":  `{"engine":"codex","model":""}`,
		"a NUL character": `{"engine":"codex","company":"a\u0000b"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.botPath(bot, "/ai"), body, f.member).Code, name)
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/ai"), `{"engine":"codex"}`, f.reader).Code)

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.botPath(bot, "/ai"), `{"engine":"codex"}`, f.member).Code,
		"an ended registration takes no change")
}

// TestRegistration_ALookIsShownWithTheBot holds that the owner's PC
// tells how a bot is drawn, that those who read the bot see it, and that
// one who is not of the organization cannot set it.
func TestRegistration_ALookIsShownWithTheBot(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	got := decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	assert.Nil(t, got.Look, "nothing was told yet")

	rec := f.do(t, "PUT", f.botPath(bot, "/look"), `{"color":"amber","face":"glasses"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	face := "glasses"
	assert.Equal(t, &apigen.BotLook{Color: "amber", Face: &face}, got.Look)

	for name, body := range map[string]string{
		"no color":        `{}`,
		"an empty part":   `{"color":"amber","head":""}`,
		"a part not one":  `{"color":"Amber Red"}`,
		"a long part":     `{"color":"` + strings.Repeat("a", 33) + `"}`,
		"a NUL character": `{"color":"a\u0000b"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", f.botPath(bot, "/look"), body, f.member).Code, name)
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", f.botPath(bot, "/look"), `{"color":"teal"}`, f.reader).Code)

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.botPath(bot, "/look"), `{"color":"teal"}`, f.member).Code,
		"an ended registration takes no change")
}

// TestRegistration_ChangeOfPlaceAfterActivationIsShownNotAsked holds
// that the bot's isolation changes under an active registration
// without asking the organization again, and that the administrators
// read when it changed.
func TestRegistration_ChangeOfPlaceAfterActivationIsShownNotAsked(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	got := decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	assert.Nil(t, got.PlaceChangedAt, "nothing has changed yet")

	assert.Equal(t, http.StatusOK, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"on_this_pc"}`, f.member).Code)
	got = decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	assert.Nil(t, got.PlaceChangedAt, "the same isolation is no change")

	rec := f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"isolated"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got = decodeBody[apigen.RegisteredBot](t, f.do(t, "GET", f.botPath(bot, ""), "", f.admin))
	require.NotNil(t, got.PlaceChangedAt, "the administrators read when it changed")
	assert.Equal(t, apigen.RegisteredBotState("active"), got.State, "and the registration is not asked again")
	require.NotNil(t, got.Isolation)
	assert.Equal(t, apigen.Isolated, *got.Isolation)

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusConflict, f.do(t, "PUT", f.botPath(bot, "/isolation"), `{"isolation":"on_this_pc"}`, f.member).Code,
		"an ended registration takes no change")
}

// TestRegistration_StaysInsideTheOrganizationAndItsPolicy holds the
// isolation of the routes: a person outside the organization is
// refused whatever the policy says, a bot of one organization is not
// reached through another, and a member the policy denies is refused.
func TestRegistration_StaysInsideTheOrganizationAndItsPolicy(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	other := createOrg(t, f.fixture, f.admin, "other")
	slug := bot.Grn[len("grn:"+f.slug+"/iam/bot/"):]

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+other+"/registered-bots/"+slug+"/mail", `{"body":"hi"}`, f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", "/orgs/"+other+"/registered-bots/"+slug+"/approval", `{"soulVersion":1}`, f.admin).Code)
	assert.Equal(t, http.StatusGone, f.do(t, "GET", "/orgs/"+other+"/registered-bots/"+slug, "", f.admin).Code)
	assert.Empty(t, f.store.mail)

	for _, c := range []struct{ method, path, body string }{
		{"POST", f.path("/registered-bots"), offerBody},
		{"GET", f.path("/registered-bots"), ""},
		{"GET", f.path("/bot-registrations"), ""},
		{"POST", f.botPath(bot, "/mail"), `{"body":"hi"}`},
		{"DELETE", f.botPath(bot, ""), ""},
	} {
		assert.Equal(t, http.StatusForbidden, f.do(t, c.method, c.path, c.body, f.nobody).Code, "%s %s", c.method, c.path)
	}

	waiting := f.request(t, offerBody)
	delete(f.allowed, permission{userGRNOf("admin-sub"), org.ActionBotRegister})
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.botPath(waiting, "/approval"), `{"soulVersion":1}`, f.admin).Code,
		"an administrator the policy denies iam:bot.register")
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionBotRead})
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code,
		"a member the policy denies iam:bot.read is told what one that is not there is (ADR-0409)")
}

// TestRegistration_HoldsItsBounds holds what a request may carry.
func TestRegistration_HoldsItsBounds(t *testing.T) {
	f := newRegistrationFixture(t)
	post := func(body string) int { return f.do(t, "POST", f.path("/registered-bots"), body, f.member).Code }
	offer := func(name, soul string) string {
		return `{"name":"` + name + `","soul":"` + soul + `","isolation":"isolated"}`
	}

	assert.Equal(t, http.StatusBadRequest, post(offer(" ", "s")), "a blank name")
	assert.Equal(t, http.StatusBadRequest, post(offer(`a\u0000`, "s")), "a NUL character in a name")
	assert.Equal(t, http.StatusBadRequest, post(offer("n", "")), "no SOUL")
	assert.Equal(t, http.StatusBadRequest, post(offer("n", strings.Repeat("s", registration.MaxSoul+1))), "a SOUL of 65537 characters")
	assert.Equal(t, http.StatusBadRequest, post(`{"name":"n","soul":"s","isolation":"strong"}`), "an unknown isolation")
	assert.Equal(t, http.StatusCreated, post(offer("n", strings.Repeat("s", registration.MaxSoul))), "a SOUL of 65536 characters")

	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.botPath(bot, "/mail"),
		`{"body":"`+strings.Repeat("a", registration.MaxBody+1)+`"}`, f.reader).Code, "a body of 65537 characters")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"a\u0000b"}`, f.reader).Code)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"),
		`{"body":"`+strings.Repeat("a", registration.MaxBody)+`"}`, f.reader).Code, "a body of 65536 characters")
}

// TestRegistration_NoStoreIsUnavailable and the routes that went with
// the owner as the bot: nothing lets the owner's session take or answer
// a registered bot's mail.
func TestRegistration_NoStoreIsUnavailableAndOwnerMailRoutesAreGone(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "POST", "/orgs/"+slug+"/registered-bots", offerBody, owner).Code)

	for _, c := range []struct{ method, path string }{
		{"GET", "/me/desktops/pc-1/mail"},
		{"PUT", "/me/desktops/pc-1/mail/m1/taken"},
		{"POST", "/me/desktops/pc-1/mail/m1/replies"},
		{"PUT", "/me/desktops/pc-1/organizations/" + slug + "/bots"},
	} {
		code := f.do(t, c.method, c.path, `{}`, owner).Code
		assert.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, code, "%s %s", c.method, c.path)
	}
}

// bearerDo calls a route with a bearer token alone, as a registered
// bot does, and no session.
func (f *registrationFixture) bearerDo(t *testing.T, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, versioned(path), strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

// activeBot registers a bot, has an administrator accept it, and has
// its owner collect the credential.
func (f *registrationFixture) activeBot(t *testing.T) (apigen.RegisteredBot, string) {
	t.Helper()
	bot := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	rec := f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := decodeBody[apigen.RegisteredBotCredential](t, rec)
	assert.Equal(t, bot.Grn, got.Bot)
	assert.True(t, strings.HasPrefix(got.Token, registration.CredentialPrefix))
	return bot, got.Token
}

// TestRegistration_TheBotReadsTakesAndAnswersItsMailWithItsOwnCredential
// holds the done condition of #2775: the registered bot lists, takes and
// replies with its credential, and neither the owner's nor an
// administrator's session reads that mailbox.
func TestRegistration_TheBotReadsTakesAndAnswersItsMailWithItsOwnCredential(t *testing.T) {
	f := newRegistrationFixture(t)
	bot, token := f.activeBot(t)
	require.Equal(t, http.StatusCreated, f.do(t, "POST", f.botPath(bot, "/mail"), `{"body":"hi"}`, f.reader).Code)

	got := decodeBody[apigen.BotMailList](t, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", token))
	require.Len(t, got.Mail, 1)
	assert.Equal(t, "hi", got.Mail[0].Body)

	for name, cookie := range map[string]*http.Cookie{"owner": f.member, "administrator": f.admin, "sender": f.reader} {
		assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", f.botPath(bot, "/mail"), "", cookie).Code,
			"the %s's session does not read the bot's mailbox", name)
		assert.Equal(t, http.StatusUnauthorized, f.do(t, "POST", f.botPath(bot, "/mail/"+got.Mail[0].Id+"/taking"), "", cookie).Code, name)
		assert.Equal(t, http.StatusUnauthorized,
			f.do(t, "POST", f.botPath(bot, "/mail/"+got.Mail[0].Id+"/reply"), `{"body":"x"}`, cookie).Code, name)
	}
	assert.Empty(t, f.store.taken, "nothing was taken by a session")

	reply := f.bearerDo(t, "POST", f.botPath(bot, "/mail/"+got.Mail[0].Id+"/reply"), `{"body":"done"}`, token)
	require.Equal(t, http.StatusCreated, reply.Code, reply.Body.String())
	assert.Equal(t, http.StatusConflict,
		f.bearerDo(t, "POST", f.botPath(bot, "/mail/"+got.Mail[0].Id+"/reply"), `{"body":"again"}`, token).Code)
	assert.Equal(t, http.StatusBadRequest,
		f.bearerDo(t, "POST", f.botPath(bot, "/mail/"+got.Mail[0].Id+"/reply"), `{"body":" "}`, token).Code)
	replies := decodeBody[apigen.BotMailList](t, f.do(t, "GET", "/me/bot-replies", "", f.reader))
	require.Len(t, replies.Mail, 1)
	assert.Equal(t, "done", replies.Mail[0].Body)

	assert.Equal(t, http.StatusNoContent, f.bearerDo(t, "POST", f.botPath(bot, "/mail/"+got.Mail[0].Id+"/taking"), "", token).Code)
	assert.Empty(t, decodeBody[apigen.BotMailList](t, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", token)).Mail)
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "POST", f.botPath(bot, "/mail/nothing/taking"), "", token).Code)
}

// TestRegistration_ACredentialIsTheirsAloneAndFollowsTheRegistration
// holds who is given one, that a second replaces the first, and that a
// credential reaches only its own bot.
func TestRegistration_ACredentialIsTheirsAloneAndFollowsTheRegistration(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member).Code,
		"a registration not yet accepted has none")
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(bot, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	for name, cookie := range map[string]*http.Cookie{"an administrator": f.admin, "another member": f.reader} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.botPath(bot, "/credential"), "", cookie).Code,
			"%s is not given the bot's credential", name)
	}
	assert.Empty(t, f.store.credentials)

	_, first := f.activeBotCredential(t, bot)
	assert.Empty(t, decodeBody[apigen.BotAccessList](t, f.do(t, "GET", f.botPath(bot, "/access"), "", f.admin)).Entries,
		"the first collection is free")
	_, second := f.activeBotCredential(t, bot)
	assert.NotEqual(t, first, second)
	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", first).Code, "a rotation revokes the old at once")
	rotations := decodeBody[apigen.BotAccessList](t, f.do(t, "GET", f.botPath(bot, "/access"), "", f.admin)).Entries
	require.Len(t, rotations, 1, "a rotation is never silent: the organization reads it")
	assert.Equal(t, apigen.BotAccessTargetCredential, rotations[0].Target)
	assert.Equal(t, apigen.BotAccessActorOwner, rotations[0].Actor)
	assert.Equal(t, http.StatusBadRequest, f.bearerDo(t, "POST", f.botPath(bot, "/access"),
		`{"actor":"owner","target":"credential","openedAt":"`+time.Now().UTC().Add(-time.Second).Format(time.RFC3339)+`"}`, second).Code,
		"the bot cannot write a rotation entry")
	assert.Equal(t, http.StatusOK, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", second).Code)

	other := f.request(t, offerBody)
	require.Equal(t, http.StatusOK, f.do(t, "POST", f.botPath(other, "/approval"), `{"soulVersion":1}`, f.admin).Code)
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "GET", f.botPath(other, "/mail"), "", second).Code,
		"a credential opens its own bot's mailbox and no other")
	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", "garam_rbt_unknown").Code)
	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", "not-a-credential").Code)
}

func (f *registrationFixture) activeBotCredential(t *testing.T, bot apigen.RegisteredBot) (apigen.RegisteredBot, string) {
	t.Helper()
	rec := f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return bot, decodeBody[apigen.RegisteredBotCredential](t, rec).Token
}

// TestRegistration_EndingRevokesTheCredential holds revocation at the
// route for an end by the owner and by an administrator.
func TestRegistration_EndingRevokesTheCredential(t *testing.T) {
	for name, ender := range map[string]func(*registrationFixture) *http.Cookie{
		"the owner":        func(f *registrationFixture) *http.Cookie { return f.member },
		"an administrator": func(f *registrationFixture) *http.Cookie { return f.admin },
	} {
		t.Run(name, func(t *testing.T) {
			f := newRegistrationFixture(t)
			bot, token := f.activeBot(t)
			require.Equal(t, http.StatusOK, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", token).Code)
			require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", ender(f)).Code)
			assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "GET", f.botPath(bot, "/mail"), "", token).Code)
			assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.botPath(bot, "/credential"), "", f.member).Code,
				"an ended registration is given no credential")
		})
	}
}

// TestRegistration_TheOrganizationReadsWhoOpenedTheBot holds the access
// record: the bot's credential writes it, an administrator reads it, the
// owner and other members do not, and it stays after the end.
func TestRegistration_TheOrganizationReadsWhoOpenedTheBot(t *testing.T) {
	f := newRegistrationFixture(t)
	bot, token := f.activeBot(t)
	opened := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	body := `{"actor":"personal_bot","target":"chat","openedAt":"` + opened + `"}`

	for name, cookie := range map[string]*http.Cookie{"owner": f.member, "administrator": f.admin} {
		assert.Equal(t, http.StatusUnauthorized, f.do(t, "POST", f.botPath(bot, "/access"), body, cookie).Code,
			"the %s's session writes no entry; the bot's credential does", name)
	}
	rec := f.bearerDo(t, "POST", f.botPath(bot, "/access"), body, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.BotAccessActorPersonalBot, decodeBody[apigen.BotAccess](t, rec).Actor)
	require.Equal(t, http.StatusCreated, f.bearerDo(t, "POST", f.botPath(bot, "/access"),
		`{"actor":"owner","target":"mailbox","openedAt":"`+time.Now().UTC().Add(-time.Second).Format(time.RFC3339)+`"}`, token).Code)

	for _, bad := range []string{
		`{"actor":"stranger","target":"chat","openedAt":"` + opened + `"}`,
		`{"actor":"owner","target":"workspace","openedAt":"` + opened + `"}`,
		`{"actor":"owner","target":"chat","openedAt":"` + time.Now().UTC().Add(time.Hour).Format(time.RFC3339) + `"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.bearerDo(t, "POST", f.botPath(bot, "/access"), bad, token).Code, bad)
	}

	got := decodeBody[apigen.BotAccessList](t, f.do(t, "GET", f.botPath(bot, "/access"), "", f.admin))
	require.Len(t, got.Entries, 2)
	assert.Equal(t, apigen.BotAccessTargetMailbox, got.Entries[0].Target, "newest first")
	for name, cookie := range map[string]*http.Cookie{"owner": f.member, "another member": f.reader} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.botPath(bot, "/access"), "", cookie).Code,
			"the %s does not read the trace of their own bot", name)
	}

	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.botPath(bot, ""), "", f.member).Code)
	assert.Equal(t, http.StatusUnauthorized, f.bearerDo(t, "POST", f.botPath(bot, "/access"), body, token).Code)
	assert.Len(t, decodeBody[apigen.BotAccessList](t, f.do(t, "GET", f.botPath(bot, "/access"), "", f.admin)).Entries, 2,
		"the record stays with the organization")
}

// TestRegistration_ThePolicyDecidesWhoRunsABotNotItsOwnership holds
// ADR-0351 at the routes: revising a SOUL and reporting isolation ask
// iam:bot.pc-host of the bot, which the owner role on it holds and an
// organization's administrator does not, though they accept and end
// registrations. Ownership is not read: a member the policy allows the
// action acts as the owner does, and the owner's own reach is the link,
// as the fixture's decider answers it.
func TestRegistration_ThePolicyDecidesWhoRunsABotNotItsOwnership(t *testing.T) {
	f := newRegistrationFixture(t)
	bot := f.request(t, offerBody)

	for _, c := range []struct{ method, rest, body string }{
		{"PUT", "/soul", `{"soul":"Reads everything."}`},
		{"PUT", "/isolation", `{"isolation":"isolated"}`},
	} {
		assert.Equal(t, http.StatusNotFound, f.do(t, c.method, f.botPath(bot, c.rest), c.body, f.admin).Code,
			"an administrator does not %s %s", c.method, c.rest)
		assert.Equal(t, http.StatusNotFound, f.do(t, c.method, f.botPath(bot, c.rest), c.body, f.reader).Code,
			"another member does not %s %s", c.method, c.rest)
	}
	assert.Equal(t, "Reads pull requests.", f.store.souls[mustGRN(t, bot.Grn)])

	f.allowed[permission{userGRNOf("reader-sub"), org.ActionBotPcHost}] = true
	rec := f.do(t, "PUT", f.botPath(bot, "/soul"), `{"soul":"Reads everything."}`, f.reader)
	require.Equal(t, http.StatusOK, rec.Code, "a member the policy allows revises it: %s", rec.Body.String())
	assert.Equal(t, "Reads everything.", f.store.souls[mustGRN(t, bot.Grn)])
	assert.Equal(t, userGRNOf("member-sub"), f.store.find(mustGRN(t, bot.Grn)).Owner,
		"and the bot's owner stays who registered it")
}

func (m *memoryRegistrations) Between(context.Context, []grn.GRN, grn.GRN, listfilter.Filter) ([]registration.Mail, error) {
	return nil, nil
}

func (m *memoryRegistrations) LatestMail(context.Context, grn.GRN, grn.GRN) (map[string]time.Time, error) {
	return nil, nil
}
