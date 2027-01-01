package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

// availableReport is a report observed at at, in which the garam-owned
// declaration id is a Bot whose condition Available is status/reason.
func availableReport(at time.Time, id, status, reason string) bot.Report {
	return bot.Report{
		ObservedAt:   at,
		Connector:    bot.ReportConnector{Version: "0.2.0", Mode: "apply", Namespaces: []string{"team-a"}, ContactInterval: bot.ContactInterval(60 * time.Second)},
		Declarations: []bot.DeclarationOutcome{},
		Objects: []bot.ReportedObject{{APIVersion: "bot.garam.sh/v1alpha1", Kind: "Bot", Namespace: "team-a",
			Name: "bot-" + id, UID: "u-" + id, Owner: bot.OwnerGaram, Generation: 1, DeclarationID: id,
			Status: json.RawMessage(fmt.Sprintf(`{"observedGeneration":1,"conditions":[{"type":"Available",`+
				`"status":%q,"reason":%q,"observedGeneration":1,"message":"text"}]}`, status, reason))}},
	}
}

// availabilityFixture declares one bot at a new instance of acme's
// connector and answers the stores and the service over them.
type availabilityFixture struct {
	pool  *pgxpool.Pool
	store *botpg.Store
	svc   *bot.AvailabilityService
	place grn.GRN
	bot   grn.GRN
}

func newAvailabilityFixture(t *testing.T) availabilityFixture {
	t.Helper()
	p := pool(t)
	s := botpg.New(p, keySpace(t, p))
	place := declarationRecords(t, p, 1)[0]
	_, _, err := s.Declare(context.Background(), place, "rev", object(t, "reviewer"))
	require.NoError(t, err)
	wakes := bot.NewWakes()
	go func() { _ = botpg.ListenAvailability(t.Context(), s, wakes) }()
	return availabilityFixture{
		pool: p, store: s, place: place, bot: bot.BotGRN(place.Organization, "rev"),
		svc: bot.NewAvailabilityService(s, apppg.New(p), bot.AvailabilityConfig{Wakes: wakes, Recheck: time.Hour}),
	}
}

// TestBotAvailability_IsJudgedFromTheKeptReportAndOnlyAChangeMovesItsVersion
// holds ADR-0197 decisions 2 to 4 at the store: a bot nothing reported
// is Unknown/NotReported, the reported condition is answered once
// reported, a judgement that repeats keeps its version and since, and a
// place silent past its interval is Unknown/PlaceUnreachable by garam's
// clock whatever the report says.
func TestBotAvailability_IsJudgedFromTheKeptReportAndOnlyAChangeMovesItsVersion(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)

	first, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)
	assert.Equal(t, bot.AvailabilityUnknown, first.Verdict.Status)
	assert.Equal(t, bot.ReasonNotReported, first.Verdict.Reason)
	assert.Equal(t, f.place, first.Place)

	require.NoError(t, f.store.KeepReport(ctx, f.place, availableReport(time.Now(), "rev", "True", "Available")))
	available, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)
	assert.Equal(t, bot.AvailabilityTrue, available.Verdict.Status)
	assert.Equal(t, "Available", available.Verdict.Reason)
	assert.Greater(t, available.Version, first.Version, "a change of status moves the version")
	assert.JSONEq(t, `{"type":"Available","status":"True","reason":"Available","observedGeneration":1,"message":"text"}`,
		string(available.Verdict.Reported), "what the place wrote stays as display data")

	again, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)
	assert.Equal(t, available.Version, again.Version, "a judgement that repeats moves nothing")
	assert.True(t, available.Since.Equal(again.Since))

	silent := time.Now().Add(-10 * time.Minute)
	require.NoError(t, f.store.EvaluateAvailability(ctx, f.place, &silent))
	unreachable, err := f.store.Availability(ctx, f.bot)
	require.NoError(t, err)
	assert.Equal(t, bot.AvailabilityUnknown, unreachable.Verdict.Status)
	assert.Equal(t, bot.ReasonPlaceUnreachable, unreachable.Verdict.Reason)
	assert.Greater(t, unreachable.Version, available.Version)
	assert.False(t, unreachable.Since.Before(available.Since))
}

// TestBotAvailability_ManyBotsAreJudgedAtOnceAsOneIsRead holds that a
// list's judgement is the one a read answers, of the named bots alone,
// and that it keeps nothing.
func TestBotAvailability_ManyBotsAreJudgedAtOnceAsOneIsRead(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	require.NoError(t, f.store.KeepReport(ctx, f.place, availableReport(time.Now(), "rev", "True", "Available")))
	contacted := time.Now()
	_, err := f.pool.Exec(ctx, `INSERT INTO instance_contacts (instance_grn, last_contact_at) VALUES ($1, $2)
		ON CONFLICT (instance_grn) DO UPDATE SET last_contact_at = EXCLUDED.last_contact_at`,
		f.place.String(), contacted)
	require.NoError(t, err)
	judged := func() map[grn.GRN]bot.Verdict {
		got, err := f.svc.Judged(ctx, []grn.GRN{
			f.bot, bot.BotGRN("other", "rev"), bot.BotGRN(f.place.Organization, "nobody"),
		}, func(g grn.GRN, err error) { t.Errorf("%s: %v", g, err) })
		require.NoError(t, err)
		return got
	}

	kept, err := f.store.Availability(ctx, f.bot)
	if err == nil {
		require.NotEqual(t, bot.AvailabilityTrue, kept.Verdict.Status, "control: nothing judged the report yet")
	}
	got := judged()
	require.Len(t, got, 1)
	after, afterErr := f.store.Availability(ctx, f.bot)
	assert.Equal(t, err == nil, afterErr == nil)
	assert.Equal(t, kept.Version, after.Version, "nothing is kept")

	read, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)
	assert.Equal(t, read.Verdict.Status, got[f.bot].Status)
	assert.Equal(t, read.Verdict.Reason, got[f.bot].Reason)

	_, err = f.pool.Exec(ctx, `UPDATE instance_contacts SET last_contact_at = now() - interval '10 minutes'
		WHERE instance_grn = $1`, f.place.String())
	require.NoError(t, err)
	assert.Equal(t, bot.ReasonPlaceUnreachable, judged()[f.bot].Reason)
}

// TestBotAvailability_AWatcherIsAnsweredAChangeAndAStaleCursorAtOnce
// holds ADR-0197 decision 5: a watcher naming the current version holds
// until a change wakes it, or until its wait ends with the current
// state, and one naming an older version is answered at once.
func TestBotAvailability_AWatcherIsAnsweredAChangeAndAStaleCursorAtOnce(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	current, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)

	started := time.Now()
	held, err := f.svc.Watch(ctx, f.bot, &current.Version, time.Second)
	require.NoError(t, err)
	assert.Equal(t, current.Version, held.Version, "the wait ran out with the current state")
	assert.GreaterOrEqual(t, time.Since(started), time.Second)

	behind := current.Version - 1
	started = time.Now()
	answered, err := f.svc.Watch(ctx, f.bot, &behind, 30*time.Second)
	require.NoError(t, err)
	assert.Equal(t, current.Version, answered.Version)
	assert.Less(t, time.Since(started), 5*time.Second, "a cursor that is behind is answered the current state at once")

	woken := make(chan bot.Availability, 1)
	go func() {
		a, err := f.svc.Watch(ctx, f.bot, &current.Version, 30*time.Second)
		if err == nil {
			woken <- a
		}
	}()
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, f.store.KeepReport(ctx, f.place, availableReport(time.Now(), "rev", "False", "Stopped")))
	require.NoError(t, f.svc.Evaluate(ctx, f.place))
	select {
	case a := <-woken:
		assert.Equal(t, bot.AvailabilityFalse, a.Verdict.Status)
		assert.Equal(t, "Stopped", a.Verdict.Reason)
		assert.Greater(t, a.Version, current.Version)
	case <-time.After(10 * time.Second):
		t.Fatal("a change did not wake the watcher held on its bot")
	}
}

// TestBotAvailability_OnlyTheBotsOfTheOrganizationAreAnswered holds
// that a bot of another organization, one declared nowhere and a
// tombstoned one are each not found, and that none of them answers
// anything.
func TestBotAvailability_OnlyTheBotsOfTheOrganizationAreAnswered(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	for name, g := range map[string]grn.GRN{
		"another organization": bot.BotGRN("other", "rev"),
		"no declaration":       bot.BotGRN(f.place.Organization, "nobody"),
	} {
		_, err := f.svc.Read(ctx, g)
		assert.ErrorIs(t, err, bot.ErrBotNotFound, name)
	}
	_, err := f.store.Tombstone(ctx, f.place, "rev")
	require.NoError(t, err)
	_, err = f.svc.Read(ctx, f.bot)
	assert.ErrorIs(t, err, bot.ErrBotNotFound, "a tombstoned declaration")
}

// TestBotAvailability_AReportSentAgainRenewsItsArrivalAndCountsOnce
// holds REP-5: a connector with nothing new sends the same observation
// again, which keeps the bot from ReportStale, while its usage events
// are kept once.
func TestBotAvailability_AReportSentAgainRenewsItsArrivalAndCountsOnce(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	observed := time.Now().UTC().Truncate(time.Second)
	report := availableReport(observed, "rev", "True", "Available")
	events := []connection.UsageEvent{modelEvent("e-1", "rev", observed, 3)}
	send := func() {
		require.NoError(t, f.store.KeepUsage(ctx, f.place, events))
		require.NoError(t, f.store.KeepReport(ctx, f.place, report))
	}
	age := func() {
		_, err := f.pool.Exec(ctx, `UPDATE bot_reports SET received_at = now() - $2::interval
			WHERE instance_grn = $1`, f.place.String(), "10 minutes")
		require.NoError(t, err)
	}

	send()
	age()
	stale, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)
	require.Equal(t, bot.ReasonReportStale, stale.Verdict.Reason, "control: an old arrival is stale")

	send()
	fresh, err := f.svc.Read(ctx, f.bot)
	require.NoError(t, err)
	assert.Equal(t, bot.AvailabilityTrue, fresh.Verdict.Status)
	assert.Equal(t, "Available", fresh.Verdict.Reason)

	month, err := f.store.ModelUsage(ctx, grn.Org(f.place.Organization))
	require.NoError(t, err)
	require.Len(t, month.Models, 1)
	assert.Equal(t, int64(3), month.Models[0].Requests, "the event sent twice counts once")
}

// TestBotAvailability_KeepsAnEgressLimitNoticeOnceForEachStop holds
// garam#2902 at the store: a bot whose condition turns EgressLimit is
// told to its organization once, its report repeating tells nothing
// more, a return from garam's own Unknown is the stop already told, and
// a stop after a start is told again. Every instance's bots are told;
// garam counts no run time and flags no instance (ADR-0326).
func TestBotAvailability_KeepsAnEgressLimitNoticeOnceForEachStop(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	org := grn.Org(f.place.Organization)
	notices := func() []bot.UsageNoticeRecord {
		u, err := f.store.Usage(ctx, org)
		require.NoError(t, err)
		return u.Notices
	}
	keep := func(status, reason string) {
		require.NoError(t, f.store.KeepReport(ctx, f.place, availableReport(time.Now(), "rev", status, reason)))
		require.NoError(t, f.svc.Evaluate(ctx, f.place))
	}

	keep("True", "Available")
	assert.Empty(t, notices(), "control: a bot that runs is told nothing")
	keep("False", bot.ReasonEgressLimit)
	keep("False", bot.ReasonEgressLimit)
	got := notices()
	require.Len(t, got, 1, "one stop is one notice")
	assert.Equal(t, bot.NoticeEgressLimit, got[0].Kind)
	assert.Equal(t, f.bot, got[0].Bot)

	silent := time.Now().Add(-10 * time.Minute)
	require.NoError(t, f.store.EvaluateAvailability(ctx, f.place, &silent))
	keep("False", bot.ReasonEgressLimit)
	assert.Len(t, notices(), 1, "a return from the place's silence is the stop already told")

	keep("True", "Available")
	keep("False", bot.ReasonEgressLimit)
	assert.Len(t, notices(), 2, "a stop after a start is told again")
}

// TestBotAvailability_ARefusalWithTheOldCapReasonKeepsNoNotice shows
// that a place still naming interface 4's removed reason
// concurrentBotCap (release 0.7.0, gone in 0.9.0) has its bot refused
// with no reason garam acts on, and its organization told nothing
// (ADR-0326).
func TestBotAvailability_ARefusalWithTheOldCapReasonKeepsNoNotice(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	org := grn.Org(f.place.Organization)
	r := availableReport(time.Now(), "rev", "True", "Available")
	r.Objects = []bot.ReportedObject{}
	r.Declarations = []bot.DeclarationOutcome{{ID: "rev", Generation: 1, Outcome: "refused",
		Message: "the namespace is full", Reason: "concurrentBotCap"}}
	require.NoError(t, f.store.KeepReport(ctx, f.place, r))
	require.NoError(t, f.svc.Evaluate(ctx, f.place))

	u, err := f.store.Usage(ctx, org)
	require.NoError(t, err)
	assert.Empty(t, u.Notices)
	a, err := f.store.Availability(ctx, f.bot)
	require.NoError(t, err)
	assert.Empty(t, a.Verdict.Notice())
}

// TestBotAvailability_KeepsADiskFullNoticeOnceForEachStop holds
// garam#2747 at the store: a bot whose condition turns DiskFull is told
// to its organization once, naming the bot, and its report repeating
// tells nothing more.
func TestBotAvailability_KeepsADiskFullNoticeOnceForEachStop(t *testing.T) {
	ctx := context.Background()
	f := newAvailabilityFixture(t)
	org := grn.Org(f.place.Organization)
	for range 2 {
		require.NoError(t, f.store.KeepReport(ctx, f.place, availableReport(time.Now(), "rev", "False", bot.ReasonDiskFull)))
		require.NoError(t, f.svc.Evaluate(ctx, f.place))
	}

	u, err := f.store.Usage(ctx, org)
	require.NoError(t, err)
	require.Len(t, u.Notices, 1, "one stop is one notice")
	assert.Equal(t, bot.NoticeDiskFull, u.Notices[0].Kind)
	assert.Equal(t, f.bot, u.Notices[0].Bot)
}
