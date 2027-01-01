package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/grn"
)

// memoryBotRecords is botrecord.Store in memory, its bound
// botrecord.MaxPersonalBots as the Postgres store's.
type memoryBotRecords struct {
	personal []botrecord.PersonalBot
	off      map[grn.GRN]time.Time
}

func (m *memoryBotRecords) find(owner, g grn.GRN) *botrecord.PersonalBot {
	for i := range m.personal {
		if m.personal[i].GRN == g && m.personal[i].Owner == owner {
			return &m.personal[i]
		}
	}
	return nil
}

func (m *memoryBotRecords) DeclarePersonal(
	_ context.Context, owner, g grn.GRN, d botrecord.Declaration,
) (botrecord.PersonalBot, bool, error) {
	held, _ := m.ListPersonal(context.Background(), owner)
	var free *botrecord.PersonalBot
	for i := range m.personal {
		b := &m.personal[i]
		switch {
		case b.Owner != owner || b.Name != d.Name:
		case d.PC == "" && b.PC != "":
			return botrecord.PersonalBot{}, false, botrecord.ErrOtherPC
		case d.PC != "" && b.PC == d.PC:
			b.PCName, b.DisplayName, b.Look, b.AI = d.PCName, d.DisplayName, d.Look, d.AI
			return *b, false, nil
		case d.PC != "" && b.PC == "" && free == nil:
			free = b
		}
	}
	if free != nil {
		free.PC, free.PCName, free.DisplayName, free.Look, free.AI = d.PC, d.PCName, d.DisplayName, d.Look, d.AI
		return *free, false, nil
	}
	if len(held) >= botrecord.MaxPersonalBots {
		return botrecord.PersonalBot{}, false, botrecord.ErrTooManyBots
	}
	b := botrecord.PersonalBot{GRN: g, Owner: owner, Name: d.Name, CreatedAt: time.Unix(0, 0).UTC(),
		PC: d.PC, PCName: d.PCName, DisplayName: d.DisplayName, Look: d.Look, AI: d.AI}
	m.personal = append(m.personal, b)
	return b, true, nil
}

func (m *memoryBotRecords) ListPersonal(_ context.Context, owner grn.GRN) ([]botrecord.PersonalBot, error) {
	var out []botrecord.PersonalBot
	for _, b := range m.personal {
		if b.Owner == owner {
			out = append(out, b)
		}
	}
	return out, nil
}

func (m *memoryBotRecords) GetPersonal(_ context.Context, g grn.GRN) (botrecord.PersonalBot, error) {
	for _, b := range m.personal {
		if b.GRN == g {
			return b, nil
		}
	}
	return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
}

func (m *memoryBotRecords) DeletePersonal(_ context.Context, owner, g grn.GRN, pc string) error {
	for i, b := range m.personal {
		if b.GRN == g && b.Owner == owner {
			if b.PC != "" && b.PC != pc {
				return botrecord.ErrOtherPC
			}
			m.personal = append(m.personal[:i], m.personal[i+1:]...)
			return nil
		}
	}
	return botrecord.ErrBotNotFound
}

func (m *memoryBotRecords) SwitchPersonal(_ context.Context, owner, g grn.GRN, off bool) (botrecord.PersonalBot, error) {
	b := m.find(owner, g)
	if b == nil {
		return botrecord.PersonalBot{}, botrecord.ErrBotNotFound
	}
	switch {
	case off && b.SwitchedOffAt == nil:
		at := time.Unix(60, 0).UTC()
		b.SwitchedOffAt = &at
	case !off:
		b.SwitchedOffAt = nil
	}
	return *b, nil
}

func (m *memoryBotRecords) SwitchOf(_ context.Context, _, g grn.GRN) (botrecord.Switch, error) {
	at, ok := m.off[g]
	if !ok {
		return botrecord.Switch{Bot: g}, nil
	}
	return botrecord.Switch{Bot: g, SwitchedOffAt: &at}, nil
}

func (m *memoryBotRecords) SetSwitch(ctx context.Context, organization, g grn.GRN, off bool) (botrecord.Switch, error) {
	if m.off == nil {
		m.off = map[grn.GRN]time.Time{}
	}
	if _, held := m.off[g]; off && !held {
		m.off[g] = time.Unix(120, 0).UTC()
	}
	if !off {
		delete(m.off, g)
	}
	return m.SwitchOf(ctx, organization, g)
}

func (m *memoryBotRecords) SwitchedOff(_ context.Context, _, g grn.GRN) (bool, error) {
	_, off := m.off[g]
	return off, nil
}

// memoryPlaces places each declared bot on an instance.
type memoryPlaces map[grn.GRN]grn.GRN

func (m memoryPlaces) BotPlace(_ context.Context, g grn.GRN) (grn.GRN, error) {
	place, ok := m[g]
	if !ok {
		return grn.GRN{}, bot.ErrBotNotFound
	}
	return place, nil
}

// personalFixture is two people signed in. A person's own bots ask
// the policy nothing: the owner is read off the record.
type personalFixture struct {
	*fixture
	member, reader *http.Cookie
}

func newPersonalFixture(t *testing.T) *personalFixture {
	t.Helper()
	f := newFixture(t)
	return &personalFixture{
		fixture: f,
		member:  f.sessionCookieFor(t, "member-sub", "Member"),
		reader:  f.sessionCookieFor(t, "reader-sub", "Reader"),
	}
}

// TestPersonalBots_APersonDeclaresListsSwitchesAndDeletesTheirOwn holds
// ADR-0362 decision 1 and 9 for a person's own bots: garam draws a GRN
// under root that carries nothing of the name, a person reads and
// changes only their own, and a switch-off is answered until undone.
func TestPersonalBots_APersonDeclaresListsSwitchesAndDeletesTheirOwn(t *testing.T) {
	f := newPersonalFixture(t)
	records := &memoryBotRecords{}
	f.server.WithBotRecords(records, memoryPlaces{})

	rec := f.do(t, "POST", "/me/bots", `{"name":"Ada's reviewer"}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	declared := decodeBody[apigen.PersonalBot](t, rec)
	g, err := grn.Parse(declared.Grn)
	require.NoError(t, err)
	assert.Equal(t, grn.RootOwner, g.Organization)
	assert.True(t, strings.HasPrefix(g.Identifier, "pb-"), g.Identifier)
	assert.Regexp(t, `^pb-[0-9a-f]+$`, g.Identifier, "the identifier carries nothing of the name")
	assert.Equal(t, userGRNOf("member-sub"), records.personal[0].Owner)
	assert.Nil(t, declared.SwitchedOffAt)
	again := decodeBody[apigen.PersonalBot](t, f.do(t, "POST", "/me/bots", `{"name":"Ada's reviewer"}`, f.member))
	assert.NotEqual(t, declared.Grn, again.Grn, "each declaration draws its own identifier")

	assert.Len(t, decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.member)).Bots, 2)
	assert.Empty(t, decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.reader)).Bots,
		"a person lists only their own")

	path := "/me/bots/" + g.Identifier
	assert.Equal(t, http.StatusConflict, f.do(t, "DELETE", path+"?deleteEmail=true", "", f.member).Code,
		"a deletion that would keep the email it was asked to delete")
	for name, req := range map[string][2]string{
		"switch off": {"PUT", path + "/switch-off"}, "switch on": {"DELETE", path + "/switch-off"},
		"delete": {"DELETE", path},
	} {
		assert.Equal(t, http.StatusNotFound, f.do(t, req[0], req[1], "", f.reader).Code, "another person may not %s it", name)
	}

	rec = f.do(t, "PUT", path+"/switch-off", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, decodeBody[apigen.PersonalBot](t, rec).SwitchedOffAt)
	listed := decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.member)).Bots
	require.NotNil(t, listed[0].SwitchedOffAt, "the list says it is off")
	rec = f.do(t, "DELETE", path+"/switch-off", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Nil(t, decodeBody[apigen.PersonalBot](t, rec).SwitchedOffAt)

	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path, "", f.member).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", path, "", f.member).Code, "a deleted bot is gone")
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", "/me/bots/no%2Fbot/switch-off", "", f.member).Code)

	for name, body := range map[string]string{
		"no name": `{"name":""}`, "a blank name": `{"name":"  "}`,
		"a name over 128": `{"name":"` + strings.Repeat("a", 129) + `"}`, "a NUL": `{"name":"a\u0000b"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", "/me/bots", body, f.member).Code, name)
	}
}

// deviceCookie signs a member in on a device that said it runs on name.
func (f *personalFixture) deviceCookie(t *testing.T, name string) *http.Cookie {
	t.Helper()
	token, err := authn.NewToken()
	require.NoError(t, err)
	session := authn.NewSession(userGRNOf("member-sub"), time.Hour)
	session.DeviceName = name
	require.NoError(t, f.sessions.Create(testCtx(t), token, session))
	return &http.Cookie{Name: f.member.Name, Value: token}
}

// TestPersonalBots_ABotIsOfThePCThatDeclaredIt holds ADR-0395 decision
// 18 at the routes: the PC and the name its session signed in with are
// answered to the owner, a second declaration of the PC is the same
// bot, and neither a request that names no PC nor one that names
// another replaces or deletes it.
func TestPersonalBots_ABotIsOfThePCThatDeclaredIt(t *testing.T) {
	const desk, lap = "desk-0123456789abcdef", "lap-0123456789abcdef"
	f := newPersonalFixture(t)
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{})
	named, renamed, nameless := f.deviceCookie(t, "Ada's desk"), f.deviceCookie(t, "Study"), f.deviceCookie(t, "")
	declare := func(body string, cookie *http.Cookie, status int) apigen.PersonalBot {
		rec := f.do(t, "POST", "/me/bots", body, cookie)
		require.Equal(t, status, rec.Code, rec.Body.String())
		return decodeBody[apigen.PersonalBot](t, rec)
	}
	refused := func(rec *httptest.ResponseRecorder) {
		require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"bot.other_pc"`)
	}

	before := declare(`{"name":"pat"}`, named, http.StatusCreated)
	assert.Nil(t, before.Pc)
	assert.Nil(t, before.PcName, "a record with no PC has no name of one")

	taken := declare(`{"name":"pat","pc":"`+desk+`"}`, named, http.StatusOK)
	assert.Equal(t, before.Grn, taken.Grn, "the first PC of the name takes the record that named none")
	require.NotNil(t, taken.Pc)
	assert.Equal(t, desk, *taken.Pc)
	require.NotNil(t, taken.PcName)
	assert.Equal(t, "Ada's desk", *taken.PcName)

	again := declare(`{"name":"pat","pc":"`+desk+`"}`, renamed, http.StatusOK)
	assert.Equal(t, before.Grn, again.Grn)
	assert.Equal(t, "Study", *again.PcName, "the last session to declare it names the PC")
	assert.Nil(t, declare(`{"name":"pat","pc":"`+desk+`"}`, nameless, http.StatusOK).PcName,
		"a session that gave no name leaves none")

	other := declare(`{"name":"pat","pc":"`+lap+`"}`, renamed, http.StatusCreated)
	assert.NotEqual(t, before.Grn, other.Grn, "a bot of the name on another PC is another bot")
	assert.Len(t, decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.member)).Bots, 2)

	refused(f.do(t, "POST", "/me/bots", `{"name":"pat"}`, named))
	path := "/me/bots/" + strings.TrimPrefix(before.Grn, "grn:root/iam/bot/")
	refused(f.do(t, "DELETE", path, "", named))
	refused(f.do(t, "DELETE", path+"?pc="+lap, "", named))
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", path+"?pc="+desk, "", f.reader).Code,
		"another person is not told that it names a PC")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "DELETE", path+"?pc=desk", "", named).Code,
		"an ID no PC draws is a wrong request, not another PC's")
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path+"?pc="+desk, "", named).Code)

	for name, pc := range map[string]string{"empty": "", "short": "desk", "a space": "desk 0123456789abcdef",
		"long": strings.Repeat("a", 65), "a line after it": desk + `\n`} {
		assert.Equal(t, http.StatusBadRequest,
			f.do(t, "POST", "/me/bots", `{"name":"kim","pc":"`+pc+`"}`, named).Code, name)
	}
}

// TestPersonalBots_ADeclarationSetsOrRemovesTheLook holds garam
// ADR-0403 at the route: a look is answered as it was sent, a
// declaration without one removes it, and one that is no look is
// refused and changes nothing.
func TestPersonalBots_ADeclarationSetsOrRemovesTheLook(t *testing.T) {
	f := newPersonalFixture(t)
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{})
	declare := func(look string) *httptest.ResponseRecorder {
		return f.do(t, "POST", "/me/bots", `{"name":"pat","pc":"desk-0123456789abcdef"`+look+`}`, f.member)
	}
	listed := func() *apigen.BotLook {
		bots := decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.member)).Bots
		require.Len(t, bots, 1)
		return bots[0].Look
	}
	head, tool := "beret", "pen"
	want := &apigen.BotLook{Color: "mint", Head: &head, Tool: &tool}

	rec := declare(`,"look":{"color":"mint","head":"beret","tool":"pen"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, want, decodeBody[apigen.PersonalBot](t, rec).Look)
	for name, look := range map[string]string{
		"no color": `{"head":"beret"}`, "nothing": `{}`, "an empty color": `{"color":""}`,
		"an empty part": `{"color":"mint","face":""}`, "no name": `{"color":"mint","tool":"<pen>"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, declare(`,"look":`+look).Code, name)
	}
	assert.Equal(t, want, listed(), "a refused look changes nothing")

	rec = declare(`,"look":{"color":"teal","hat":"cap"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "hat", "a member garam does not know is dropped")
	assert.Equal(t, &apigen.BotLook{Color: "teal"}, listed())
	require.Equal(t, http.StatusOK, declare(`,"look":{"color":"coral"}`).Code)
	assert.Equal(t, &apigen.BotLook{Color: "coral"}, listed())
	require.Equal(t, http.StatusOK, declare("").Code)
	assert.Nil(t, listed())
}

// TestPersonalBots_ADeclarationSetsOrRemovesTheAI holds garam ADR-0416
// at the route: what the bot runs on is answered as it was sent, a
// declaration without it removes it, and one that names nothing is
// refused and changes nothing.
func TestPersonalBots_ADeclarationSetsOrRemovesTheAI(t *testing.T) {
	f := newPersonalFixture(t)
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{})
	declare := func(ai string) *httptest.ResponseRecorder {
		return f.do(t, "POST", "/me/bots", `{"name":"pat","pc":"desk-0123456789abcdef"`+ai+`}`, f.member)
	}
	listed := func() *apigen.PersonalBotAI {
		bots := decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.member)).Bots
		require.Len(t, bots, 1)
		return bots[0].Ai
	}
	model := "claude-opus-5-6"
	want := &apigen.PersonalBotAI{Engine: "claude-code", Model: &model}

	rec := declare(`,"ai":{"engine":"claude-code","model":"claude-opus-5-6"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, want, decodeBody[apigen.PersonalBot](t, rec).Ai)
	for name, ai := range map[string]string{
		"no engine": `{"model":"claude-opus-5-6"}`, "an empty engine": `{"engine":""}`,
		"an empty model": `{"engine":"claude-code","model":""}`, "a control character": `{"engine":"a\nb"}`,
		"a long engine": `{"engine":"` + strings.Repeat("a", botrecord.MaxEngine+1) + `"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, declare(`,"ai":`+ai).Code, name)
	}
	assert.Equal(t, want, listed(), "a refused declaration changes nothing")

	require.Equal(t, http.StatusOK, declare(`,"ai":{"engine":"codex"}`).Code)
	assert.Equal(t, &apigen.PersonalBotAI{Engine: "codex"}, listed())
	require.Equal(t, http.StatusOK, declare("").Code)
	assert.Nil(t, listed())
}

// TestPersonalBots_APersonHoldsFifty holds botrecord.MaxPersonalBots
// at the route: the fifty-first is 429.
func TestPersonalBots_APersonHoldsFifty(t *testing.T) {
	f := newPersonalFixture(t)
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{})
	for i := range botrecord.MaxPersonalBots {
		require.Equal(t, http.StatusCreated,
			f.do(t, "POST", "/me/bots", `{"name":"bot `+strconv.Itoa(i)+`"}`, f.member).Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, f.do(t, "POST", "/me/bots", `{"name":"one more"}`, f.member).Code)
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", "/me/bots", `{"name":"another's"}`, f.reader).Code,
		"the bound is each person's")
}

// TestBotSwitch_AnOrganizationsBotIsSwitchedByWhoMayRegisterIt holds
// ADR-0362 decision 9 for an organization's bots: a declared bot and a
// registered one are switched by a holder of iam:bot.register on the
// bot, the member who registered one included, and an identifier the
// organization holds no live bot of is 404.
func TestBotSwitch_AnOrganizationsBotIsSwitchedByWhoMayRegisterIt(t *testing.T) {
	f := newRegistrationFixture(t)
	records := &memoryBotRecords{}
	acme := orgGRNOf(f.slug)
	declared := bot.BotGRN(f.slug, "reviewer")
	elsewhere := bot.BotGRN(f.slug, "placed-elsewhere")
	f.server.WithBotRecords(records, memoryPlaces{
		declared:  grn.New(f.slug, "instance", "one"),
		elsewhere: grn.New("globex", "instance", "two"),
	})
	registered := f.store.add(acme, userGRNOf("member-sub"), registration.Bot{State: registration.StateActive})
	ended := f.store.add(acme, userGRNOf("member-sub"), registration.Bot{State: registration.StateEnded})
	path := func(g grn.GRN) string { return f.path("/bots/" + g.Identifier + "/switch-off") }

	for name, g := range map[string]grn.GRN{"a declared bot": declared, "a registered bot": registered.GRN} {
		rec := f.do(t, "PUT", path(g), "", f.admin)
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", name, rec.Body.String())
		sw := decodeBody[apigen.BotSwitch](t, rec)
		assert.Equal(t, g.String(), sw.Bot)
		require.NotNil(t, sw.SwitchedOffAt, name)
		off, err := records.SwitchedOff(testCtx(t), grn.Org(g.Organization), g)
		require.NoError(t, err)
		assert.True(t, off, name)
		got := decodeBody[apigen.BotSwitch](t, f.do(t, "GET", path(g), "", f.admin))
		assert.NotNil(t, got.SwitchedOffAt, "%s reads as off", name)
		rec = f.do(t, "DELETE", path(g), "", f.admin)
		require.Equal(t, http.StatusOK, rec.Code, name)
		assert.Nil(t, decodeBody[apigen.BotSwitch](t, rec).SwitchedOffAt, name)
	}

	assert.Equal(t, http.StatusOK, f.do(t, "PUT", path(registered.GRN), "", f.member).Code,
		"the member who registered a bot switches it, by the owner role on it")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", path(declared), "", f.member).Code,
		"a member without iam:bot.register on a declared bot does not")
	assert.Equal(t, http.StatusForbidden, f.do(t, "DELETE", path(registered.GRN), "", f.reader).Code,
		"another member does not")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", path(declared), "", f.nobody).Code,
		"one who is no member does not")

	for name, g := range map[string]grn.GRN{
		"an identifier never declared":           bot.BotGRN(f.slug, "never"),
		"a registration that ended":              ended.GRN,
		"a bot placed on another organization's": elsewhere,
	} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", path(g), "", f.admin).Code, name)
	}
	_, stillOff := records.off[declared]
	assert.False(t, stillOff, "the declared bot was switched back on")
}
