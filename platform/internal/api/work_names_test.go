package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// memoryWorkNames keeps what it was last told, and answers each owner
// their own.
type memoryWorkNames struct {
	botwork.Store
	reports []botwork.Report
	works   map[grn.GRN][]botwork.Named
	refused []grn.GRN
	err     error
	heard   []string
	deaf    error
}

func (m *memoryWorkNames) Heard(_ context.Context, session string, _ time.Time) error {
	m.heard = append(m.heard, session)
	return m.deaf
}

func (m *memoryWorkNames) Report(_ context.Context, r botwork.Report, _ time.Time) (int64, []grn.GRN, error) {
	if m.err != nil {
		return 0, nil, m.err
	}
	m.reports = append(m.reports, r)
	return r.Revision, m.refused, nil
}

func (m *memoryWorkNames) Mine(_ context.Context, owner grn.GRN, bot *grn.GRN, _ time.Time) ([]botwork.Named, error) {
	if m.err != nil {
		return nil, m.err
	}
	if bot != nil && len(m.works[owner]) == 0 {
		return nil, botwork.ErrNoBot
	}
	return m.works[owner], nil
}

// marked is in every name these tests send, and in no answer but the
// owner's.
const marked = "CANARY-일이름-7f3a"

const workBot = "grn:root/iam/bot/pb-00aa"

func workEntry(name, more string) string {
	return `{"revision":1,"changes":[{"bot":"` + workBot + `","id":"0123456789abcdef","name":"` + name +
		`","state":"running","startedSecondsAgo":5` + more + `}]}`
}

// TestWorkNames_AReportIsReadStrictly holds ADR-0418 decision 11: a
// member the specification does not name and a name that is too long or
// of two lines are refused, and no refusal quotes any part of them. The
// report every refusal is one change from is kept.
func TestWorkNames_AReportIsReadStrictly(t *testing.T) {
	f := newPersonalFixture(t)
	store := &memoryWorkNames{}
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{}).WithWorkNames(store)
	logged := captureReports(t)

	rec := f.do(t, "PUT", "/me/work-names", workEntry(marked, ""), f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, store.reports, 1)
	assert.Equal(t, marked, store.reports[0].Changes[0].Name)
	assert.Equal(t, userGRNOf("member-sub"), store.reports[0].Owner)
	assert.NotEmpty(t, store.reports[0].Session)
	assert.Empty(t, decodeBody[apigen.WorkNamesState](t, rec).Refused)

	for name, body := range map[string]string{
		"a member of an entry":  workEntry("a", `,"`+marked+`":1`),
		"a step":                workEntry("a", `,"steps":[{"command":"`+marked+`"}]`),
		"a member of the body":  `{"revision":1,"text":"` + marked + `"}`,
		"a name of 61":          workEntry(marked+strings.Repeat("a", 61-len([]rune(marked))), ""),
		"a name of two lines":   workEntry(marked+`\nmore`, ""),
		"a separator of lines":  workEntry(marked+`\u2028more`, ""),
		"broken JSON":           `{"revision":1,"changes":[{"name":"` + marked,
		"a second value":        workEntry("a", "") + `{"text":"` + marked + `"}`,
		"a name not of text":    `{"revision":1,"changes":[{"name":["` + marked + `"]}]}`,
		"a bot that is no GRN":  strings.Replace(workEntry(marked, ""), workBot, marked, 1),
		"an id too short":       strings.Replace(workEntry(marked, ""), "0123456789abcdef", "short", 1),
		"an unknown state":      strings.Replace(workEntry(marked, ""), "running", marked, 1),
		"a time before its own": strings.Replace(workEntry(marked, ""), `:5`, `:-1`, 1),
		"no revision":           strings.Replace(workEntry(marked, ""), `"revision":1,`, "", 1),
	} {
		rec := f.do(t, "PUT", "/me/work-names", body, f.member)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "CANARY", name)
	}
	assert.Len(t, store.reports, 1, "nothing refused is kept")

	store.err = errorx.New(errorx.KindUnavailable, "the key service is away")
	rec = f.do(t, "PUT", "/me/work-names", workEntry(marked, ""), f.member)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotContains(t, rec.Body.String(), "CANARY")
	rec = f.do(t, "PUT", "/me/work-names", workEntry(marked, ""))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.NotContains(t, rec.Body.String(), "CANARY")
	assert.NotContains(t, logged.String(), "CANARY")
}

// TestWorkNames_AreTheirOwnersAlone holds that the list names no
// organization, asks no policy and answers each person their own, and
// that a bot of another's reads as one that does not exist.
func TestWorkNames_AreTheirOwnersAlone(t *testing.T) {
	f := newPersonalFixture(t)
	ended := time.Now().UTC()
	store := &memoryWorkNames{works: map[grn.GRN][]botwork.Named{userGRNOf("member-sub"): {{
		Bot: grn.New("root", "bot", "pb-00aa"), ID: "0123456789abcdef", Name: marked,
		State: botwork.Done, StartedAt: ended.Add(-time.Minute), EndedAt: &ended,
	}}}}
	f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{}).WithWorkNames(store)
	// The policy service's mock answers nothing here, so a route that
	// asked it would fail the test.

	rec := f.do(t, "GET", "/me/work-names", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	mine := decodeBody[apigen.MyWorkNames](t, rec)
	require.Len(t, mine.Works, 1)
	assert.Equal(t, marked, mine.Works[0].Name)
	assert.False(t, mine.Now.IsZero())

	rec = f.do(t, "GET", "/me/work-names", "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.MyWorkNames](t, rec).Works)
	others := f.do(t, "GET", "/me/work-names?bot="+workBot, "", f.reader)
	none := f.do(t, "GET", "/me/work-names?bot=grn:root/iam/bot/pb-ffff", "", f.reader)
	unnamed := f.do(t, "GET", "/me/work-names?bot=nothing", "", f.reader)
	for _, rec := range []string{others.Body.String(), none.Body.String(), unnamed.Body.String()} {
		assert.Equal(t, others.Body.String(), rec)
		assert.NotContains(t, rec, "CANARY")
	}
	assert.Equal(t, http.StatusNotFound, others.Code)
	assert.Equal(t, http.StatusNotFound, unnamed.Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/me/work-names", "").Code)
}

// A PC sends its names only as they change, so what it says of its bots
// is how garam knows it is still there.
func TestWorkNames_APCIsHeardByWhatItsBotsAreDoing(t *testing.T) {
	f := newPresenceFixture(t)
	store := &memoryWorkNames{}
	f.server.WithBotRecords(&memoryBotRecords{}, nil).WithWorkNames(store)

	rec := f.do(t, "PUT", "/me/runner",
		`{"revision":1,"changes":[{"bot":"`+f.bot+`","status":"working"}]}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, store.heard, 1)
	assert.NotEmpty(t, store.heard[0])
}

// What a PC says of its bots is kept before it is marked heard, so a
// failure to mark it does not refuse the report.
func TestWorkNames_AReportOfBotsStandsWhereThePCIsNotMarkedHeard(t *testing.T) {
	f := newPresenceFixture(t)
	store := &memoryWorkNames{deaf: errorx.New(errorx.KindUnavailable, "the database is away")}
	f.server.WithBotRecords(&memoryBotRecords{}, nil).WithWorkNames(store)
	logged := captureReports(t)

	rec := f.do(t, "PUT", "/me/runner",
		`{"revision":1,"changes":[{"bot":"`+f.bot+`","status":"working"}]}`, f.member)

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, store.heard, 1)
	assert.Contains(t, logged.String(), "was not marked heard")
}

// A token a bot holds is no person's session: the routes of the names
// refuse the delegated one, an errand's and a bearer that is none.
func TestWorkNames_ABotsTokensAreRefused(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	store := &memoryWorkNames{works: map[grn.GRN][]botwork.Named{userGRNOf("member-sub"): {{
		Bot: d.bot, ID: "0123456789abcdef", Name: marked, State: botwork.Running, StartedAt: time.Now(),
	}}}}
	d.f.server.WithBotRecords(&memoryBotRecords{}, memoryPlaces{}).WithWorkNames(store)

	for name, token := range map[string]string{
		"delegated": d.issue(t),
		"an errand": d.issueErrand(t, d.bot, "errand-1", 1, "iam:document.read"),
		"declared":  d.issueDeclared(t),
	} {
		for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: workEntry("a", "")} {
			rec := d.send(t, method, "/me/work-names", body, token, d.proving)
			assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code,
				"%s %s: %s", name, method, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "CANARY", name)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequest(method, versioned("/me/work-names"), strings.NewReader(workEntry("a", "")))
		req.Header.Set("Authorization", "Bearer a-bots-own-token")
		rec := httptest.NewRecorder()
		d.f.handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "%s: %s", method, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "CANARY")
	}
	assert.Empty(t, store.reports)
}
