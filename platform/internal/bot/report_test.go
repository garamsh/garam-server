package bot_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/operator"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// report is a report REP-1 and REP-2 admit: an outcome and a
// garam-owned object of decl-a, and a cluster-owned object. Each case
// below changes one member of it.
const report = `{"observedAt":"2026-11-24T12:00:00Z",
	"connector":{"version":"0.1.0","mode":"apply","namespaces":["team-a"]},
	"declarations":[{"id":"decl-a","generation":1,"outcome":"applied"}],
	"objects":[
		{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","namespace":"team-a","name":"reviewer","uid":"u1",
		 "owner":"garam","generation":1,"cluster":"grn:acme/iam/instance/5f60710a1b2c3d4e","declarationId":"decl-a",
		 "orphaned":false,"status":{}},
		{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","namespace":"team-a","name":"mira","uid":"u2",
		 "owner":"cluster","generation":3,"spec":{"persona":{"role":"Lead"}},"status":{"phase":"Ready"}}]}`

var reporter = grn.New("acme", app.InstanceType, "5f60710a1b2c3d4e")

func TestParseReport_RefusesWhatTheInterfaceRefuses(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"no observedAt", `"observedAt":"2026-11-24T12:00:00Z",`, ``},
		{"an unknown mode", `"mode":"apply"`, `"mode":"push"`},
		{"no namespaces", `,"namespaces":["team-a"]`, ``},
		{"no objects", `"objects":[`, `"other":[`},
		{"an unknown outcome", `"outcome":"applied"`, `"outcome":"done"`},
		{"an outcome with no generation", `"generation":1,"outcome"`, `"outcome"`},
		{"a Secret (REP-7)", `"kind":"Bot","namespace":"team-a","name":"mira"`, `"kind":"Secret","namespace":"team-a","name":"mira"`},
		{"a ConfigMap (REP-7)", `"kind":"Bot","namespace":"team-a","name":"mira"`, `"kind":"ConfigMap","namespace":"team-a","name":"mira"`},
		{"an undeclared kind (REP-7)", `"kind":"Bot","namespace":"team-a","name":"mira"`, `"kind":"Pod","namespace":"team-a","name":"mira"`},
		{"an unknown owner", `"owner":"cluster"`, `"owner":"nobody"`},
		{"an object with no status", `,"status":{"phase":"Ready"}`, ``},
		{"not a report", report, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(report, tc.from, tc.to, 1)
			require.NotEqual(t, report, raw, "the case changes the report")
			_, err := bot.ParseReport([]byte(raw))
			assert.Error(t, err)
		})
	}
	r, err := bot.ParseReport([]byte(report))
	require.NoError(t, err, "the control: the unchanged report is admitted")
	assert.Len(t, r.Objects, 2)
}

// TestParseReport_ReadsTheTrustPolicyAccessREP13Names holds REP-13: an
// access it names is kept, with the policy read under it as sent; no
// access is none; an unknown access, a policy an access of none could
// not have read, and a policy that is not a spec are refused.
func TestParseReport_ReadsTheTrustPolicyAccessREP13Names(t *testing.T) {
	with := func(members string) []byte {
		return []byte(strings.Replace(report, `"namespaces":["team-a"]`, `"namespaces":["team-a"],`+members, 1))
	}
	r, err := bot.ParseReport([]byte(report))
	require.NoError(t, err)
	assert.Equal(t, bot.TrustPolicyAccessNone, r.Connector.Access(), "a report naming none reads as none")

	policy := `{"requireSignature":true,"cosign":{"publicKeys":["k"]}}`
	r, err = bot.ParseReport(with(`"trustPolicyAccess":"read","trustPolicy":` + policy))
	require.NoError(t, err)
	assert.Equal(t, bot.TrustPolicyAccessRead, r.Connector.Access())
	assert.JSONEq(t, policy, string(r.Connector.TrustPolicy))
	r, err = bot.ParseReport(with(`"trustPolicyAccess":"write","trustPolicy":null`))
	require.NoError(t, err, "write, with no policy read")
	assert.Nil(t, r.Connector.TrustPolicy)

	for name, members := range map[string]string{
		"an access it does not name":     `"trustPolicyAccess":"admin"`,
		"an access that is not a string": `"trustPolicyAccess":true`,
		"a policy with no access":        `"trustPolicy":` + policy,
		"a policy under none":            `"trustPolicyAccess":"none","trustPolicy":` + policy,
		"a policy that is not an object": `"trustPolicyAccess":"read","trustPolicy":[]`,
		"a policy of the wrong form":     `"trustPolicyAccess":"read","trustPolicy":{"requireSignature":"yes"}`,
	} {
		_, err := bot.ParseReport(with(members))
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), name)
	}
}

// TestParseReport_KeepsTheDefinitionsReleaseAndRefusesAMalformedOne
// holds REP-12: a report's connector.definitions.release is read, one
// without definitions is from a cluster whose release garam does not
// know, and definitions with no release or one that is not
// <major>.<minor>.<patch> of whole numbers are refused.
func TestParseReport_KeepsTheDefinitionsReleaseAndRefusesAMalformedOne(t *testing.T) {
	with := func(definitions string) []byte {
		return []byte(strings.Replace(report, `"namespaces":["team-a"]`, `"namespaces":["team-a"],"definitions":`+definitions, 1))
	}
	r, err := bot.ParseReport([]byte(report))
	require.NoError(t, err)
	_, known := r.Connector.DefinitionsRelease()
	assert.False(t, known, "a report without definitions names no release")

	r, err = bot.ParseReport(with(`{"release":"0.15.0"}`))
	require.NoError(t, err)
	release, known := r.Connector.DefinitionsRelease()
	assert.True(t, known)
	assert.Equal(t, "0.15.0", release)
	kept, err := json.Marshal(r.Connector)
	require.NoError(t, err)
	assert.Contains(t, string(kept), `"definitions":{"release":"0.15.0"}`, "kept as sent")

	for _, definitions := range []string{`{}`, `{"release":""}`, `{"release":"0.15"}`, `{"release":"v0.15.0"}`,
		`{"release":"0.15.0-rc.1"}`, `{"release":"01.2.3"}`, `{"release":"+1.2.3"}`, `{"release":15}`, `"0.15.0"`} {
		_, err := bot.ParseReport(with(definitions))
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), definitions)
	}
}

func TestParseReport_AdmitsARefusedOutcome(t *testing.T) {
	raw := strings.Replace(report, `"outcome":"applied"`, `"outcome":"refused","message":"the namespace is full"`, 1)

	r, err := bot.ParseReport([]byte(raw))

	require.NoError(t, err)
	assert.Equal(t, "refused", r.Declarations[0].Outcome)
}

// reports is bot.ReportStore holding placed as the identifiers
// placed on reporter, and recording what it was asked to keep.
type reports struct {
	bot.ReportStore
	placed map[string]bool
	asked  []string
	kept   *bot.Report
	usage  []connection.UsageEvent
	err    error
}

func (s *reports) KeepUsage(_ context.Context, _ grn.GRN, events []connection.UsageEvent) error {
	s.usage = append(s.usage, events...)
	return nil
}

func (s *reports) PlacedDeclarationIDs(_ context.Context, g grn.GRN, ids []string) (map[string]bool, error) {
	s.asked = ids
	out := map[string]bool{}
	for _, id := range ids {
		if g == reporter && s.placed[id] {
			out[id] = true
		}
	}
	return out, nil
}

func (s *reports) KeepReport(_ context.Context, _ grn.GRN, r bot.Report) error {
	s.kept = &r
	return s.err
}

func names(r *bot.Report) []string {
	var out []string
	for _, o := range r.Declarations {
		out = append(out, "outcome:"+o.ID)
	}
	for _, o := range r.Objects {
		out = append(out, o.Owner+":"+o.Name)
	}
	return out
}

// TestReport_KeepsOnlyWhatNamesADeclarationPlacedOnTheRecord holds
// REP-8: an outcome or an object naming an identifier not placed on the
// reporting record is kept nowhere, nor a garam-owned object whose
// marker names another record, and a cluster-owned object naming none
// is kept.
func TestReport_KeepsOnlyWhatNamesADeclarationPlacedOnTheRecord(t *testing.T) {
	parse := func(raw string) bot.Report {
		r, err := bot.ParseReport([]byte(raw))
		require.NoError(t, err)
		return r
	}
	store := &reports{placed: map[string]bool{"decl-a": true}}
	svc := bot.NewService(nil, nil, store, nil, bot.Config{})

	require.NoError(t, svc.Report(context.Background(), reporter, parse(report)))
	assert.Equal(t, []string{"decl-a"}, store.asked)
	assert.Equal(t, []string{"outcome:decl-a", "garam:reviewer", "cluster:mira"}, names(store.kept),
		"the control: everything names a declaration placed here, or none")

	foreign := strings.ReplaceAll(report, `"decl-a"`, `"decl-theirs"`)
	require.NoError(t, svc.Report(context.Background(), reporter, parse(foreign)))
	assert.Equal(t, []string{"cluster:mira"}, names(store.kept), "another record's identifier is dropped")

	marked := strings.Replace(report, `"cluster":"grn:acme/iam/instance/5f60710a1b2c3d4e"`,
		`"cluster":"grn:acme/iam/instance/0000000000000000"`, 1)
	require.NoError(t, svc.Report(context.Background(), reporter, parse(marked)))
	assert.Equal(t, []string{"outcome:decl-a", "cluster:mira"}, names(store.kept), "an object marked for another record is dropped")

	unmarked := strings.Replace(report, `"declarationId":"decl-a",`, ``, 1)
	require.NoError(t, svc.Report(context.Background(), reporter, parse(unmarked)))
	assert.Equal(t, []string{"outcome:decl-a", "cluster:mira"}, names(store.kept), "a garam-owned object naming no declaration is dropped")

	claimed := strings.Replace(report, `"owner":"cluster","generation":3,`,
		`"owner":"cluster","generation":3,"declarationId":"decl-theirs",`, 1)
	require.NoError(t, svc.Report(context.Background(), reporter, parse(claimed)))
	assert.Equal(t, []string{"outcome:decl-a", "garam:reviewer"}, names(store.kept),
		"a cluster-owned object naming an identifier not placed here is dropped")
}

func TestReport_ARecordDeletedMeanwhileIsNoClient(t *testing.T) {
	r, err := bot.ParseReport([]byte(report))
	require.NoError(t, err)
	svc := bot.NewService(nil, nil, &reports{err: app.ErrInstanceNotFound}, nil, bot.Config{})
	assert.ErrorIs(t, svc.Report(context.Background(), reporter, r), operator.ErrClientInvalid)
}

func TestReport_IsBoundedPerInstance(t *testing.T) {
	r, err := bot.ParseReport([]byte(report))
	require.NoError(t, err)
	svc := bot.NewService(nil, nil, &reports{}, nil, bot.Config{})
	for range bot.ReportsPerInstance {
		require.NoError(t, svc.Report(context.Background(), reporter, r))
	}
	var exceeded *operator.Exceeded
	assert.ErrorAs(t, svc.Report(context.Background(), reporter, r), &exceeded)
	other := grn.New("acme", app.InstanceType, "0000000000000001")
	assert.NoError(t, svc.Report(context.Background(), other, r), "the control: another record has its own bound")
}

// withUsage is report carrying items as its usage (REP-14).
func withUsage(items ...string) string {
	return strings.Replace(report, `"objects":[`, `"usage":[`+strings.Join(items, ",")+`],"objects":[`, 1)
}

// usageItem is a gateway usage event e of declaration id.
func usageItem(e, id string, requests int) string {
	b, _ := json.Marshal(map[string]any{"id": e, "source": "/sluice/node-a", "type": connection.UsageTypeLLMUsage,
		"time": "2026-11-24T11:59:00Z", "data": map[string]any{"declarationId": id, "route": "anthropic",
			"model": "claude-sonnet", "requests": requests, "inputTokens": 10 * requests}})
	return string(b)
}

func TestParseReport_RefusesMalformedUsageAndDropsUnknownTypes(t *testing.T) {
	unknown := `{"id":"e-9","source":"/sluice/node-a","type":"sh.garam.sluice.dns.refused","time":"2026-11-24T11:59:00Z","data":{}}`
	r, err := bot.ParseReport([]byte(withUsage(usageItem("e-1", "decl-a", 2), unknown)))
	require.NoError(t, err)
	require.Len(t, r.Usage, 1, "an event of a type garam does not know is ignored")
	assert.Equal(t, "e-1", r.Usage[0].ID)

	for name, item := range map[string]string{
		"no id":           usageItem("", "decl-a", 1),
		"no declaration":  usageItem("e-1", "", 1),
		"a count below 0": usageItem("e-1", "decl-a", -1),
	} {
		_, err := bot.ParseReport([]byte(withUsage(item)))
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), name)
	}
}

// TestReport_KeepsUsageOfPlacedDeclarationsApartFromTheReport holds
// REP-14 with REP-8: the events of a declaration placed on the record
// are kept, another record's are not, and the kept report holds none.
func TestReport_KeepsUsageOfPlacedDeclarationsApartFromTheReport(t *testing.T) {
	r, err := bot.ParseReport([]byte(withUsage(usageItem("e-1", "decl-a", 2), usageItem("e-2", "decl-theirs", 4))))
	require.NoError(t, err)
	store := &reports{placed: map[string]bool{"decl-a": true}}
	svc := bot.NewService(nil, nil, store, nil, bot.Config{})

	require.NoError(t, svc.Report(context.Background(), reporter, r))

	require.Len(t, store.usage, 1)
	assert.Equal(t, "e-1", store.usage[0].ID)
	assert.Empty(t, store.kept.Usage, "the kept report carries no usage")
	assert.Contains(t, store.asked, "decl-theirs", "usage's declarations are asked after with the rest")
}
