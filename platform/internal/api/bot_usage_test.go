package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// fakeUsage answers the month it was given, whatever organization asks.
type fakeUsage struct {
	bot.UsageStore
	month bot.Usage
	asked []grn.GRN
}

func (s *fakeUsage) Usage(_ context.Context, o grn.GRN, _ int) (bot.Usage, error) {
	s.asked = append(s.asked, o)
	return s.month, nil
}

// TestBotUsage_IsReadByAMemberWithItsStateAndNotices holds ADR-0237 at
// the browser route: a member holding iam:bot.read reads the month's
// count, its limit, the state the policy gives them and the notices
// kept; one without the permission is refused, and a server given no
// policy answers the route unavailable.
func TestBotUsage_IsReadByAMemberWithItsStateAndNotices(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	path := "/orgs/" + slug + "/bot-usage"
	noticed := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	store := &fakeUsage{month: bot.Usage{
		Period: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Hours: 80, Limit: 100,
		Notices: []bot.UsageNoticeRecord{
			{Kind: bot.NoticeWarning, At: noticed},
			{Kind: bot.NoticeEgressLimit, At: noticed.Add(time.Hour), Bot: bot.BotGRN("acme", "rev")},
			{Kind: bot.NoticeConcurrentBotCap, At: noticed.Add(2 * time.Hour), Bot: bot.BotGRN("acme", "third")},
			{Kind: bot.NoticeDiskFull, At: noticed.Add(3 * time.Hour), Bot: bot.BotGRN("acme", "rev")},
		},
	}}

	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotRead})
	f.server.WithBotUsage(store, bot.UsagePolicy{})
	rec := f.do(t, "GET", path, "", owner)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, "no policy, no metering to report")

	f.server.WithBotUsage(store, bot.UsagePolicy{DefaultHours: 100, WarnPercent: 80})
	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", path, "", other).Code, "a person without iam:bot.read")

	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeBody[apigen.BotUsage](t, rec)
	assert.Equal(t, 80, body.Hours)
	assert.Equal(t, 100, body.Limit)
	assert.Equal(t, apigen.BotUsageState("warning"), body.State)
	require.Len(t, body.Notices, 4)
	assert.Equal(t, apigen.BotUsageNoticesKind("warning"), body.Notices[0].Kind)
	assert.True(t, noticed.Equal(body.Notices[0].At))
	assert.Nil(t, body.Notices[0].Bot, "a notice of the month names no bot")
	assert.Equal(t, apigen.BotUsageNoticesKindEgressLimit, body.Notices[1].Kind)
	require.NotNil(t, body.Notices[1].Bot)
	assert.Equal(t, bot.BotGRN("acme", "rev").String(), *body.Notices[1].Bot, "an egress-limit notice names its bot")
	assert.Equal(t, apigen.BotUsageNoticesKindConcurrentBotCap, body.Notices[2].Kind)
	require.NotNil(t, body.Notices[2].Bot)
	assert.Equal(t, bot.BotGRN("acme", "third").String(), *body.Notices[2].Bot, "a refusal past the cap names its bot")
	assert.Equal(t, apigen.BotUsageNoticesKindDiskFull, body.Notices[3].Kind)
	require.NotNil(t, body.Notices[3].Bot)
	assert.Equal(t, bot.BotGRN("acme", "rev").String(), *body.Notices[3].Bot, "a stop for a full disk names its bot")
	assert.Equal(t, "2026-12-01", body.Period.Format("2006-01-02"))
	require.Len(t, store.asked, 1)
	assert.Equal(t, grn.Org(slug), store.asked[0], "the month asked for is the route's organization")
}
