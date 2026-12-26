package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// fakeAvailability keeps the judgements a test sets and answers each as
// kept; the place of a bot is the one it was set with.
type fakeAvailability struct {
	bot.AvailabilityStore
	kept map[string]bot.Availability
	// unread holds the places whose report does not decode.
	unread map[grn.GRN]bool
	// reads counts the reads and judgements asked of the store.
	reads int
}

func (s *fakeAvailability) set(a bot.Availability) { s.kept[a.Bot.String()] = a }

// BotPlaces and ReportArrivals answer, as a report would say it, what
// each bot was set with.
func (s *fakeAvailability) BotPlaces(_ context.Context, bots []grn.GRN) (map[grn.GRN]grn.GRN, time.Time, error) {
	s.reads++
	places := map[grn.GRN]grn.GRN{}
	for _, g := range bots {
		if a, ok := s.kept[g.String()]; ok {
			places[g] = a.Place
		}
	}
	return places, time.Now(), nil
}

func (s *fakeAvailability) ReportArrivals(_ context.Context, places []grn.GRN) (map[grn.GRN]bot.ReportArrival, error) {
	s.reads++
	arrivals := map[grn.GRN]bot.ReportArrival{}
	for _, place := range places {
		if s.unread[place] {
			arrivals[place] = bot.ReportArrival{Err: errorx.New(errorx.KindDataLoss, "decode report")}
			continue
		}
		report := &bot.Report{}
		for _, a := range s.kept {
			if a.Place != place {
				continue
			}
			report.Objects = append(report.Objects, bot.ReportedObject{
				Kind: "Bot", Owner: bot.OwnerGaram, DeclarationID: a.Bot.Identifier,
				Status: json.RawMessage(fmt.Sprintf(`{"conditions":[{"type":"Available","status":%q,"reason":%q}]}`,
					a.Verdict.Status, a.Verdict.Reason)),
			})
		}
		arrivals[place] = bot.ReportArrival{Report: report, ReceivedAt: time.Now()}
	}
	return arrivals, nil
}

func (s *fakeAvailability) BotPlace(_ context.Context, g grn.GRN) (grn.GRN, error) {
	s.reads++
	a, ok := s.kept[g.String()]
	if !ok {
		return grn.GRN{}, bot.ErrBotNotFound
	}
	return a.Place, nil
}

func (s *fakeAvailability) EvaluateAvailability(context.Context, grn.GRN, *time.Time) error {
	s.reads++
	return nil
}

func (s *fakeAvailability) Availability(_ context.Context, g grn.GRN) (bot.Availability, error) {
	s.reads++
	a, ok := s.kept[g.String()]
	if !ok {
		return bot.Availability{}, bot.ErrBotNotFound
	}
	return a, nil
}

func seedAvailability(f *fixture, orgSlug, id string, version int64) bot.Availability {
	a := bot.Availability{
		Bot: bot.BotGRN(orgSlug, id), Place: grn.New(orgSlug, "instance", "place-1"),
		Since: time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC), Version: version,
		Verdict: bot.Verdict{Status: bot.AvailabilityTrue, Reason: "Available"},
	}
	f.availability.set(a)
	return a
}

// TestBotAvailability_IsReadByAMemberAndDecidedOnTheOrganization holds
// ADR-0197 decision 6 at the browser route: a member holding
// iam:bot.read reads the answer, one without it is refused 403, a bot
// of another organization is 404 for a reader of its own, and a wait
// past 50 seconds is refused.
func TestBotAvailability_IsReadByAMemberAndDecidedOnTheOrganization(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	seedAvailability(f, slug, "rev", 7)
	seedAvailability(f, "other", "rev", 3)
	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotRead})
	path := "/orgs/" + slug + "/bots/rev/availability"

	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeBody[apigen.BotAvailability](t, rec)
	assert.Equal(t, apigen.BotAvailabilityStatus("True"), body.Status)
	assert.Equal(t, "Available", body.Reason)
	assert.EqualValues(t, 7, body.Version)

	rec = f.do(t, "GET", "/orgs/"+slug+"/bots/nobody/availability", "", owner)
	assert.Equal(t, http.StatusNotFound, rec.Code, "a bot declared nowhere")

	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", path, "", other).Code,
		"a person without iam:bot.read on the organization")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", path+"?wait=51", "", owner).Code)

	held := time.Now()
	rec = f.do(t, "GET", path+"?after=7&wait=1", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.GreaterOrEqual(t, time.Since(held), time.Second, "the cursor names the current version, so the wait is held")
	rec = f.do(t, "GET", path+"?after=6&wait=30", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Less(t, time.Since(held), 10*time.Second, "a cursor that is behind is answered at once")
}
