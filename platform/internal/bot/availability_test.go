package bot_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
)

var judgedAt = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// reportWith is a report of decl-a's Bot holding the status JSON
// given, from a connector that sent contactInterval ("" for none).
func reportWith(t *testing.T, interval, status string) *bot.Report {
	t.Helper()
	extra := ""
	if interval != "" {
		extra = `,"contactInterval":` + interval
	}
	raw := fmt.Sprintf(`{"observedAt":"2026-11-24T12:00:00Z",
		"connector":{"version":"0.2.0","mode":"apply","namespaces":["team-a"]%s},
		"declarations":[],
		"objects":[{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","namespace":"team-a","name":"reviewer",
		 "uid":"u1","owner":"garam","generation":1,"declarationId":"decl-a","status":%s}]}`, extra, status)
	r, err := bot.ParseReport([]byte(raw))
	require.NoError(t, err)
	return &r
}

func available(reason, status string) string {
	return fmt.Sprintf(`{"observedGeneration":4,"conditions":[{"type":"Running","status":"True"},`+
		`{"type":"Available","status":%q,"reason":%q,"observedGeneration":4,"message":"text"}]}`, status, reason)
}

func ago(d time.Duration) *time.Time {
	t := judgedAt.Add(-d)
	return &t
}

func TestJudge_AgesTheReportByGaramsClockInTheOrderOfREP11(t *testing.T) {
	live := reportWith(t, "60", available("Available", "True"))
	for _, tc := range []struct {
		name     string
		evidence bot.AvailabilityEvidence
		status   bot.AvailabilityStatus
		reason   string
	}{
		{"a live place and a fresh report", bot.AvailabilityEvidence{Report: live, ReceivedAt: judgedAt.Add(-time.Minute), LastContactAt: ago(time.Second)},
			bot.AvailabilityTrue, "Available"},
		{"a place silent past its interval and 60 seconds", bot.AvailabilityEvidence{Report: live, ReceivedAt: judgedAt.Add(-time.Minute), LastContactAt: ago(121 * time.Second)},
			bot.AvailabilityUnknown, bot.ReasonPlaceUnreachable},
		{"a place silent exactly its interval and 60 seconds", bot.AvailabilityEvidence{Report: live, ReceivedAt: judgedAt.Add(-time.Minute), LastContactAt: ago(120 * time.Second)},
			bot.AvailabilityTrue, "Available"},
		{"a place that sent no interval is given 300 seconds", bot.AvailabilityEvidence{Report: reportWith(t, "", available("Available", "True")), ReceivedAt: judgedAt.Add(-time.Minute), LastContactAt: ago(359 * time.Second)},
			bot.AvailabilityTrue, "Available"},
		{"a place that sent no interval, silent past 360 seconds", bot.AvailabilityEvidence{Report: reportWith(t, "", available("Available", "True")), ReceivedAt: judgedAt.Add(-time.Minute), LastContactAt: ago(361 * time.Second)},
			bot.AvailabilityUnknown, bot.ReasonPlaceUnreachable},
		{"a report past 360 seconds of a place still in contact", bot.AvailabilityEvidence{Report: live, ReceivedAt: judgedAt.Add(-361 * time.Second), LastContactAt: ago(time.Second)},
			bot.AvailabilityUnknown, bot.ReasonReportStale},
		{"an unreachable place outranks a stale report", bot.AvailabilityEvidence{Report: live, ReceivedAt: judgedAt.Add(-time.Hour), LastContactAt: ago(time.Hour)},
			bot.AvailabilityUnknown, bot.ReasonPlaceUnreachable},
		{"a stale report outranks one without the bot", bot.AvailabilityEvidence{Report: reportWith(t, "60", `{"conditions":[]}`), ReceivedAt: judgedAt.Add(-time.Hour), LastContactAt: ago(time.Second)},
			bot.AvailabilityUnknown, bot.ReasonReportStale},
		{"a report with no Available condition", bot.AvailabilityEvidence{Report: reportWith(t, "60", `{"conditions":[{"type":"Running","status":"True"}]}`), ReceivedAt: judgedAt, LastContactAt: ago(time.Second)},
			bot.AvailabilityUnknown, bot.ReasonNotReported},
		{"no report at all", bot.AvailabilityEvidence{LastContactAt: ago(time.Second)},
			bot.AvailabilityUnknown, bot.ReasonNotReported},
		{"a place that never made contact", bot.AvailabilityEvidence{},
			bot.AvailabilityUnknown, bot.ReasonNotReported},
		{"a place reporting the bot cannot take a message", bot.AvailabilityEvidence{Report: reportWith(t, "60", available("Stopped", "False")), ReceivedAt: judgedAt, LastContactAt: ago(time.Second)},
			bot.AvailabilityFalse, "Stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := bot.Judge("decl-a", tc.evidence, judgedAt)
			assert.Equal(t, tc.status, v.Status)
			assert.Equal(t, tc.reason, v.Reason)
		})
	}
}

func TestJudge_TakesOnlyTheValuesSTA2Names(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		want   bot.AvailabilityStatus
		reason string
	}{
		{"a reason a later release adds acts on the status alone", available("Hibernating", "False"), bot.AvailabilityFalse, bot.ReasonUnrecognized},
		{"a reason a later release adds, of a bot that can take a message", available("Warming", "True"), bot.AvailabilityTrue, bot.ReasonUnrecognized},
		{"a status that is none of the three", available("Available", "Maybe"), bot.AvailabilityUnknown, bot.ReasonUnrecognized},
		{"a status Unknown keeps the reason the place gave", available("Starting", "Unknown"), bot.AvailabilityUnknown, "Starting"},
		{"the stop of a workspace for its egress, which release 0.11.0 names", available("EgressLimit", "False"), bot.AvailabilityFalse, bot.ReasonEgressLimit},
		{"a bot its place queues for room on its cluster, which release 0.12.0 names", available("Queued", "False"), bot.AvailabilityFalse, bot.ReasonQueued},
		{"the stop of a workspace that filled its disk, which release 0.12.0 names", available("DiskFull", "False"), bot.AvailabilityFalse, bot.ReasonDiskFull},
		{"a condition that is not an object", `{"conditions":[{"type":"Available","status":true}]}`, bot.AvailabilityUnknown, bot.ReasonUnrecognized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := bot.Judge("decl-a", bot.AvailabilityEvidence{
				Report: reportWith(t, "60", tc.status), ReceivedAt: judgedAt, LastContactAt: ago(time.Second),
			}, judgedAt)
			assert.Equal(t, tc.want, v.Status)
			assert.Equal(t, tc.reason, v.Reason)
			assert.NotEmpty(t, v.Reported, "what the place wrote stays as display data")
		})
	}
}

func TestJudge_ReadsTheObservedGenerationAndOnlyOfTheNamedBot(t *testing.T) {
	r := reportWith(t, "60", available("Available", "True"))
	v := bot.Judge("decl-a", bot.AvailabilityEvidence{Report: r, ReceivedAt: judgedAt, LastContactAt: ago(time.Second)}, judgedAt)
	require.NotNil(t, v.ObservedGeneration)
	assert.EqualValues(t, 4, *v.ObservedGeneration)
	other := bot.Judge("decl-b", bot.AvailabilityEvidence{Report: r, ReceivedAt: judgedAt, LastContactAt: ago(time.Second)}, judgedAt)
	assert.Equal(t, bot.ReasonNotReported, other.Reason, "an object of another declaration is not this bot's")
}

func TestParseReport_TakesAContactIntervalFrom30To300WholeSecondsAndNoOther(t *testing.T) {
	for interval, want := range map[string]time.Duration{
		"30": 30 * time.Second, "300": 300 * time.Second, "60.0": 60 * time.Second,
		"29": bot.DefaultContactInterval, "301": bot.DefaultContactInterval, "45.5": bot.DefaultContactInterval,
		`"60"`: bot.DefaultContactInterval, "null": bot.DefaultContactInterval, "-1": bot.DefaultContactInterval,
	} {
		t.Run(interval, func(t *testing.T) {
			r := reportWith(t, interval, `{"conditions":[]}`)
			assert.Equal(t, want, r.Connector.ContactInterval.Duration(), "the report is kept all the same")
		})
	}
}

// refusedReport is a report whose declaration decl-a the place refused
// for reason, and which holds no object of it.
func refusedReport(t *testing.T, reason string) *bot.Report {
	t.Helper()
	raw := fmt.Sprintf(`{"observedAt":"2026-11-24T12:00:00Z",
		"connector":{"version":"0.2.0","mode":"apply","namespaces":["team-a"]},
		"declarations":[{"id":"decl-a","generation":1,"outcome":"refused","message":"the plan admits 1","reason":%q}],
		"objects":[]}`, reason)
	r, err := bot.ParseReport([]byte(raw))
	require.NoError(t, err)
	return &r
}

func TestJudge_ABotRefusedPastItsPlansCapIsFalseAndToldAsANotice(t *testing.T) {
	judgedAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	contact := judgedAt.Add(-time.Second)
	at := func(r *bot.Report) bot.AvailabilityEvidence {
		return bot.AvailabilityEvidence{Report: r, ReceivedAt: judgedAt, LastContactAt: &contact}
	}

	v := bot.Judge("decl-a", at(refusedReport(t, "concurrentBotCap")), judgedAt)
	assert.Equal(t, bot.AvailabilityFalse, v.Status, "the place said why it does not run the bot (REP-11, release 0.7.0)")
	assert.Equal(t, bot.ReasonConcurrentBotCap, v.Reason)
	assert.Equal(t, bot.NoticeConcurrentBotCap, v.Notice())

	other := bot.Judge("decl-a", at(refusedReport(t, "somethingLater")), judgedAt)
	assert.Equal(t, bot.ReasonNotReported, other.Reason, "a reason garam does not know is a refusal with none")
	assert.Empty(t, other.Notice())
	assert.Equal(t, bot.ReasonNotReported, bot.Judge("decl-b", at(refusedReport(t, "concurrentBotCap")), judgedAt).Reason,
		"another bot's refusal is not this one's")
	stale := bot.AvailabilityEvidence{Report: refusedReport(t, "concurrentBotCap"), ReceivedAt: judgedAt.Add(-time.Hour), LastContactAt: &contact}
	assert.Equal(t, bot.ReasonReportStale, bot.Judge("decl-a", stale, judgedAt).Reason, "a stale report outranks it")
}

func TestVerdict_NoticeNamesTheStopsAndRefusalsToldOnceEach(t *testing.T) {
	assert.Equal(t, bot.NoticeEgressLimit, bot.Verdict{Status: bot.AvailabilityFalse, Reason: bot.ReasonEgressLimit}.Notice())
	assert.Equal(t, bot.NoticeDiskFull, bot.Verdict{Status: bot.AvailabilityFalse, Reason: bot.ReasonDiskFull}.Notice())
	assert.Empty(t, bot.Verdict{Status: bot.AvailabilityFalse, Reason: "Stopped"}.Notice())
	assert.Empty(t, bot.Verdict{Status: bot.AvailabilityUnknown, Reason: bot.ReasonEgressLimit}.Notice())
}
