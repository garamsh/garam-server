package api_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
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

func (m *memoryBotRecords) DeclarePersonal(_ context.Context, owner, g grn.GRN, name string) (botrecord.PersonalBot, error) {
	held, _ := m.ListPersonal(context.Background(), owner)
	if len(held) >= botrecord.MaxPersonalBots {
		return botrecord.PersonalBot{}, botrecord.ErrTooManyBots
	}
	b := botrecord.PersonalBot{GRN: g, Owner: owner, Name: name, CreatedAt: time.Unix(0, 0).UTC()}
	m.personal = append(m.personal, b)
	return b, nil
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

func (m *memoryBotRecords) DeletePersonal(_ context.Context, owner, g grn.GRN) error {
	for i, b := range m.personal {
		if b.GRN == g && b.Owner == owner {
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
	assert.NotContains(t, strings.ToLower(g.Identifier), "ada", "the identifier carries nothing of the name")
	assert.Equal(t, userGRNOf("member-sub"), records.personal[0].Owner)
	assert.Nil(t, declared.SwitchedOffAt)
	again := decodeBody[apigen.PersonalBot](t, f.do(t, "POST", "/me/bots", `{"name":"Ada's reviewer"}`, f.member))
	assert.NotEqual(t, declared.Grn, again.Grn, "each declaration draws its own identifier")

	assert.Len(t, decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.member)).Bots, 2)
	assert.Empty(t, decodeBody[apigen.PersonalBotList](t, f.do(t, "GET", "/me/bots", "", f.reader)).Bots,
		"a person lists only their own")

	path := "/me/bots/" + g.Identifier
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
