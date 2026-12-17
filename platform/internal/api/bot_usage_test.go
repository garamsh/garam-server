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

func (s *fakeUsage) Usage(_ context.Context, o grn.GRN) (bot.Usage, error) {
	s.asked = append(s.asked, o)
	return s.month, nil
}

// TestBotUsage_IsReadByAMemberWithTheMonthsStops holds the browser
// route: a member holding iam:bot.read reads the month's stops of the
// organization's bots, each naming its bot, and no count, limit or state
// (ADR-0326); one without the permission is refused, and a server given
// no store answers the route unavailable.
func TestBotUsage_IsReadByAMemberWithTheMonthsStops(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	path := "/orgs/" + slug + "/bot-usage"
	noticed := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	store := &fakeUsage{month: bot.Usage{
		Period: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Notices: []bot.UsageNoticeRecord{
			{Kind: bot.NoticeEgressLimit, At: noticed, Bot: bot.BotGRN("acme", "rev")},
			{Kind: bot.NoticeDiskFull, At: noticed.Add(time.Hour), Bot: bot.BotGRN("acme", "rev")},
		},
	}}

	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotRead})
	rec := f.do(t, "GET", path, "", owner)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, "no store, nothing to report")

	f.server.WithBotUsage(store)
	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", path, "", other).Code, "a person without iam:bot.read")

	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), `"hours"`)
	assert.NotContains(t, rec.Body.String(), `"limit"`)
	body := decodeBody[apigen.BotUsage](t, rec)
	require.Len(t, body.Notices, 2)
	assert.Equal(t, apigen.BotUsageNoticesKindEgressLimit, body.Notices[0].Kind)
	assert.True(t, noticed.Equal(body.Notices[0].At))
	assert.Equal(t, bot.BotGRN("acme", "rev").String(), body.Notices[0].Bot, "an egress-limit notice names its bot")
	assert.Equal(t, apigen.BotUsageNoticesKindDiskFull, body.Notices[1].Kind)
	assert.Equal(t, bot.BotGRN("acme", "rev").String(), body.Notices[1].Bot, "a stop for a full disk names its bot")
	assert.Equal(t, "2026-12-01", body.Period.Format("2006-01-02"))
	require.Len(t, store.asked, 1)
	assert.Equal(t, grn.Org(slug), store.asked[0], "the month asked for is the route's organization")
}
