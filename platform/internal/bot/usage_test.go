package bot_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// usageStore counts as the database does: a month of hours an
// organization, the notices once each, and the organizations whose
// tokens were revoked.
type usageStore struct {
	metered map[grn.GRN]bool
	limits  map[string]int
	hours   map[string]int
	notices map[string][]string
	revoked []string
}

func newUsageStore(metered ...grn.GRN) *usageStore {
	u := &usageStore{metered: map[grn.GRN]bool{}, limits: map[string]int{}, hours: map[string]int{}, notices: map[string][]string{}}
	for _, g := range metered {
		u.metered[g] = true
	}
	return u
}

func (u *usageStore) Admit(_ context.Context, instance grn.GRN, defaultHours int) (bot.Admission, error) {
	if !u.metered[instance] {
		return bot.Admission{}, nil
	}
	org := grn.Org(instance.Organization)
	limit := defaultHours
	if own, ok := u.limits[org.String()]; ok {
		limit = own
	}
	a := bot.Admission{Metered: true, Organization: org, Limit: limit, Hours: u.hours[org.String()]}
	if a.Hours < limit {
		u.hours[org.String()]++
		a.Hours, a.Granted = u.hours[org.String()], true
	}
	return a, nil
}

func (u *usageStore) Notice(_ context.Context, org grn.GRN, kind string) (bool, error) {
	for _, held := range u.notices[org.String()] {
		if held == kind {
			return false, nil
		}
	}
	u.notices[org.String()] = append(u.notices[org.String()], kind)
	return true, nil
}

func (u *usageStore) RevokeMeteredBotTokens(_ context.Context, org grn.GRN) error {
	u.revoked = append(u.revoked, org.String())
	return nil
}

func (u *usageStore) Usage(context.Context, grn.GRN, int) (bot.Usage, error) { return bot.Usage{}, nil }

// newMeteredService is newBotService counting bot-hours on usage under
// policy.
func newMeteredService(usage *usageStore, policy bot.UsagePolicy) (bot.Service, *botTokens) {
	store := &botTokens{placed: map[string]bool{"decl-a": true}}
	hosts := &hosting{hosts: map[grn.GRN]bool{selfInstallation: true}}
	svc := bot.NewService(store, nil, nil, store, bot.Config{
		TokenEndpoint: operator.NewTokenEndpoint(tokenURL, ""), Decisions: hosts, Usage: usage, UsagePolicy: policy,
	})
	return svc, store
}

func exchange() bot.BotExchange {
	return bot.BotExchange{KeyThumbprint: jkt, SpendProof: spendable, ActorToken: actorToken, Subject: placedBot}
}

var fiveHours = bot.UsagePolicy{DefaultHours: 5, WarnPercent: 80}

func TestMintBotToken_CountsAnHourAndTellsTheOrganizationBeforeAndAtTheLimit(t *testing.T) {
	usage := newUsageStore(self)
	svc, store := newMeteredService(usage, fiveHours)
	org := grn.Org(self.Organization).String()

	for hour := 1; hour <= 5; hour++ {
		_, err := svc.MintBotToken(t.Context(), exchange())
		require.NoError(t, err, "hour %d", hour)
		assert.Equal(t, hour, usage.hours[org])
		switch {
		case hour < 4:
			assert.Empty(t, usage.notices[org], "nothing is told below the warning share")
		case hour == 4:
			assert.Equal(t, []string{bot.NoticeWarning}, usage.notices[org], "the warning comes at 80%% of 5, before the limit")
		}
	}
	assert.Equal(t, []string{bot.NoticeWarning, bot.NoticeLimit}, usage.notices[org], "each is told once, the limit when the last hour is granted")
	assert.Len(t, store.recorded, 5)
	assert.Empty(t, usage.revoked)
}

func TestMintBotToken_RefusesTheHourPastTheLimitAndRevokesTheOrganizationsTokensAlone(t *testing.T) {
	usage := newUsageStore(self)
	svc, store := newMeteredService(usage, fiveHours)
	for range 5 {
		_, err := svc.MintBotToken(t.Context(), exchange())
		require.NoError(t, err)
	}

	token, err := svc.MintBotToken(t.Context(), exchange())

	require.ErrorIs(t, err, bot.ErrUsageLimitReached)
	assert.Nil(t, token)
	assert.Len(t, store.recorded, 6, "the token is kept before the hour is counted, and revoked with the organization's")
	assert.Equal(t, []string{grn.Org(self.Organization).String()}, usage.revoked, "only the organization's tokens")
	assert.Contains(t, usage.notices[grn.Org(self.Organization).String()], bot.NoticeStopped)
	assert.Equal(t, 5, usage.hours[grn.Org(self.Organization).String()], "a refusal counts no hour")
}

func TestMintBotToken_CountsNothingOffTheDefaultClusterOrWithoutAPolicyOrForABotNotPlaced(t *testing.T) {
	t.Run("an instance that is not metered", func(t *testing.T) {
		usage := newUsageStore()
		svc, _ := newMeteredService(usage, fiveHours)
		_, err := svc.MintBotToken(t.Context(), exchange())
		require.NoError(t, err)
		assert.Empty(t, usage.hours)
	})
	t.Run("a deployment that configured no limit", func(t *testing.T) {
		usage := newUsageStore(self)
		svc, _ := newMeteredService(usage, bot.UsagePolicy{})
		_, err := svc.MintBotToken(t.Context(), exchange())
		require.NoError(t, err)
		assert.Empty(t, usage.hours)
	})
	t.Run("a token that cannot be kept", func(t *testing.T) {
		usage := newUsageStore(self)
		svc, store := newMeteredService(usage, fiveHours)
		store.actorGone = true
		_, err := svc.MintBotToken(t.Context(), exchange())
		require.Error(t, err)
		assert.Empty(t, usage.hours, "a write that fails spends no hour")
	})
	t.Run("a bot no declaration places", func(t *testing.T) {
		usage := newUsageStore(self)
		svc, _ := newMeteredService(usage, fiveHours)
		e := exchange()
		e.Subject = bot.BotGRN(self.Organization, "nothing").String()
		_, err := svc.MintBotToken(t.Context(), e)
		require.Error(t, err)
		assert.Empty(t, usage.hours, "an identifier no declaration names burns no hour")
	})
}

func TestMintBotToken_TakesTheOrganizationsOwnLimitBeforeTheDefault(t *testing.T) {
	usage := newUsageStore(self)
	usage.limits[grn.Org(self.Organization).String()] = 1
	svc, _ := newMeteredService(usage, fiveHours)

	_, err := svc.MintBotToken(t.Context(), exchange())
	require.NoError(t, err)
	assert.Equal(t, []string{bot.NoticeWarning, bot.NoticeLimit}, usage.notices[grn.Org(self.Organization).String()],
		"a limit of one warns and stops at the one hour")
	_, err = svc.MintBotToken(t.Context(), exchange())
	assert.ErrorIs(t, err, bot.ErrUsageLimitReached)
}

func TestUsagePolicy_ReadsAStateFromHoursAndLimit(t *testing.T) {
	p := fiveHours
	assert.True(t, p.Valid())
	assert.False(t, bot.UsagePolicy{DefaultHours: 5, WarnPercent: 100}.Valid(), "a warning at the limit is no warning before it")
	for hours, want := range map[int]bot.UsageState{0: bot.UsageOK, 3: bot.UsageOK, 4: bot.UsageWarning, 5: bot.UsageLimit, 6: bot.UsageLimit} {
		assert.Equal(t, want, p.State(hours, 5), "%d hours of 5", hours)
	}
}
