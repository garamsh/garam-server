package policyrelay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// written is a file's parts as they are written. Read runs what it is
// given again while that answers that it is out of reach.
type written struct {
	files map[string]*bytes.Buffer
	reads int
}

func (w *written) Read(ctx context.Context, read func(ctx context.Context) error) error {
	for {
		w.reads++
		if err := read(ctx); !errorx.IsKind(err, errorx.KindUnavailable) {
			return err
		}
	}
}

func (w *written) Create(name string, _ bool) (io.Writer, error) {
	w.files[name] = &bytes.Buffer{}
	return w.files[name], nil
}

func (w *written) Pass(orgexport.Item) { panic("nothing of the policy service is passed") }

func (w *written) LeaveOutOlder(int) { panic("the policy service has no email") }

// holding is a policy service that has these rows of acme.
type holding struct {
	versions []policyrelay.ExportedVersion
	records  []policyrelay.AuditRecord
	// fails are answered one after another before the first page.
	fails []error
}

func (h *holding) failing() error {
	if len(h.fails) == 0 {
		return nil
	}
	err := h.fails[0]
	h.fails = h.fails[1:]
	return err
}

func (h *holding) ExportPolicies(_ context.Context, org grn.GRN, after policyrelay.VersionPlace, limit int) ([]policyrelay.ExportedVersion, error) {
	if err := h.failing(); err != nil {
		return nil, err
	}
	if org != grn.Org("acme") {
		return nil, nil
	}
	left := slices.DeleteFunc(slices.Clone(h.versions), func(v policyrelay.ExportedVersion) bool {
		return v.PolicyGRN < after.Policy || v.PolicyGRN == after.Policy && v.Version.Number <= after.Version
	})
	return left[:min(limit, len(left))], nil
}

func (h *holding) ExportRecords(_ context.Context, org grn.GRN, after int64, limit int) ([]policyrelay.AuditRecord, error) {
	if org != grn.Org("acme") {
		return nil, nil
	}
	left := slices.DeleteFunc(slices.Clone(h.records), func(r policyrelay.AuditRecord) bool { return r.ID <= after })
	return left[:min(limit, len(left))], nil
}

// called answers the names of these people.
type called map[string]string

func (c called) ListByGRNs(_ context.Context, grns []grn.GRN) ([]*user.User, error) {
	var out []*user.User
	for _, g := range grns {
		if name := c[g.String()]; name != "" {
			out = append(out, &user.User{GRN: g, Nickname: name})
		}
	}
	return out, nil
}

// export writes what h has and answers the two files.
func export(t *testing.T, h *holding, names called) (rules []map[string]any, lines []string) {
	t.Helper()
	w := &written{files: map[string]*bytes.Buffer{}}
	require.NoError(t, policyrelay.NewExport(h, names).WriteExport(context.Background(), grn.Org("acme"), w))
	require.Len(t, w.files, 2)
	require.NoError(t, json.Unmarshal(w.files["organization/rules.json"].Bytes(), &rules))
	return rules, strings.Split(strings.TrimSuffix(w.files["records/rules-and-refusals.jsonl"].String(), "\n"), "\n")
}

var noon = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func versionOf(id string, number int32, body policyrelay.Body) policyrelay.ExportedVersion {
	return policyrelay.ExportedVersion{
		PolicyGRN: "grn:acme/iam/policy/" + id, CreatedAt: noon,
		Policy:  policyrelay.Policy{ID: id, Name: "named " + id, Kind: body.Kind, Status: policyrelay.StatusActive, DefaultVersion: 1, UpdatedAt: noon.Add(time.Hour)},
		Version: policyrelay.Version{Number: number, Body: body, CreatedBy: "grn:root/iam/user/ada", CreatedAt: noon.Add(time.Minute)},
	}
}

func TestExport_ARuleHasEachOfItsVersions(t *testing.T) {
	permit := policyrelay.Body{Kind: policyrelay.KindPermit, Text: "permit (principal, action, resource);"}
	link := policyrelay.Body{Kind: policyrelay.KindRoleLink, Link: &policyrelay.RoleLink{
		Role: policyrelay.RoleAdmin, Scope: policyrelay.ScopeOrganization, Principal: grn.New("acme", "group", "eng"), Resource: grn.Org("acme"),
	}}

	since := versionOf("b", 2, permit)
	since.DividedActions = true
	rules, _ := export(t, &holding{versions: []policyrelay.ExportedVersion{versionOf("a", 1, link), versionOf("b", 1, permit), since}}, nil)

	require.Len(t, rules, 2)
	assert.Equal(t, map[string]any{
		"grn": "grn:acme/iam/policy/a", "name": "named a", "kind": "role-link", "status": "active", "defaultVersion": 1.0,
		"createdAt": "2027-01-01T12:00:00Z", "updatedAt": "2027-01-01T13:00:00Z",
		"versions": []any{map[string]any{
			"version": 1.0, "createdAt": "2027-01-01T12:01:00Z", "createdBy": "grn:root/iam/user/ada",
			"roleLink":       map[string]any{"role": "admin", "scope": "organization", "principal": "grn:acme/iam/group/eng", "resource": "grn:root/iam/org/acme"},
			"dividedActions": false,
		}},
	}, rules[0])
	require.Len(t, rules[1]["versions"], 2)
	assert.Equal(t, true, rules[1]["versions"].([]any)[1].(map[string]any)["dividedActions"])
}

// TestExport_AnEmptyOrganizationHasBothFiles: a reader tells none from
// one that the file says nothing of.
func TestExport_AnEmptyOrganizationHasBothFiles(t *testing.T) {
	rules, lines := export(t, &holding{}, nil)

	assert.Empty(t, rules)
	assert.Equal(t, []string{""}, lines)
}

// TestExport_GoesOnPastAPageWithinARule has rules of 7 versions, of
// which a page ends within one.
func TestExport_GoesOnPastAPageWithinARule(t *testing.T) {
	h := &holding{}
	for i := range 2*orgexport.PageSize + 10 {
		h.versions = append(h.versions, versionOf(fmt.Sprintf("p-%04d", i/7), int32(i%7+1), policyrelay.Body{Kind: policyrelay.KindPermit, Text: "x"}))
		h.records = append(h.records, policyrelay.AuditRecord{ID: int64(i + 1), Kind: policyrelay.AuditWrite, Outcome: "created", FirstAt: noon})
	}

	rules, lines := export(t, h, nil)

	require.Len(t, rules, 30)
	for _, r := range rules {
		assert.Len(t, r["versions"], 7)
	}
	assert.Len(t, lines, len(h.records))
}

func TestExport_ARecordIsALineOfTheAccessLog(t *testing.T) {
	const ada, bob, bot, org = "grn:root/iam/user/ada", "grn:root/iam/user/bob", "grn:acme/iam/bot/helper", "grn:root/iam/org/acme"
	names := called{ada: "Ada", bob: "Bob"}
	for name, c := range map[string]struct {
		record policyrelay.AuditRecord
		want   string
	}{
		"a write": {
			policyrelay.AuditRecord{ID: 7, Kind: policyrelay.AuditWrite, FirstAt: noon, LastAt: noon, Count: 1, Service: "platform", Subject: ada, Action: "iam:policy.write", Resource: "grn:acme/iam/policy/p-1", Outcome: "version-added", PolicyIDs: []string{"grn:acme/iam/policy/p-1"}, VersionFrom: 1, VersionTo: 2},
			`{"id":"rule-record-7","at":"2027-01-01T12:00:00Z","who":{"kind":"person","grn":"` + ada + `","name":"Ada"},"kind":"rules","event":"rule.version-added","item":{"grn":"grn:acme/iam/policy/p-1"},"result":"allowed","before":{"version":1},"after":{"version":2},"undoable":false,"service":"platform"}`,
		},
		"a rename by a bot for its owner": {
			policyrelay.AuditRecord{ID: 8, Kind: policyrelay.AuditWrite, FirstAt: noon, LastAt: noon, Count: 1, Subject: ada, Actor: bot, Resource: "grn:acme/iam/policy/p-1", Outcome: "renamed", NameFrom: "old", NameTo: "new"},
			`{"id":"rule-record-8","at":"2027-01-01T12:00:00Z","who":{"kind":"bot","grn":"` + bot + `"},"owner":{"grn":"` + ada + `","name":"Ada"},"kind":"rules","event":"rule.renamed","item":{"grn":"grn:acme/iam/policy/p-1","name":"new"},"result":"allowed","before":{"name":"old"},"after":{"name":"new"},"undoable":false}`,
		},
		"a write of garam's own, part of a change": {
			policyrelay.AuditRecord{ID: 9, Kind: policyrelay.AuditWrite, FirstAt: noon, LastAt: noon, Count: 1, Resource: "grn:acme/iam/policy/link-scoped-x", Outcome: "created", VersionTo: 1, Change: "31"},
			`{"id":"rule-record-9","at":"2027-01-01T12:00:00Z","who":{"kind":"garam"},"kind":"rules","event":"rule.created","item":{"grn":"grn:acme/iam/policy/link-scoped-x"},"result":"allowed","after":{"version":1},"undoable":false,"partOfChange":"change-31"}`,
		},
		"a refusal of an organization's bot": {
			policyrelay.AuditRecord{ID: 10, Kind: policyrelay.AuditDenial, FirstAt: noon, LastAt: noon.Add(time.Minute), Count: 3, Subject: org, Actor: bot, Askers: []string{bob}, Action: "iam:bot.watch", Resource: bot, Outcome: "deny", PolicyIDs: []string{"grn:acme/iam/policy/p-1"}},
			`{"id":"rule-record-10","at":"2027-01-01T12:00:00Z","who":{"kind":"bot","grn":"` + bot + `"},"owner":{"grn":"` + org + `"},"askedBy":[{"grn":"` + bob + `","name":"Bob"}],"kind":"bots","event":"iam:bot.watch","item":{"grn":"` + bot + `"},"result":"denied","count":3,"lastAt":"2027-01-01T12:01:00Z","undoable":false,"rules":["grn:acme/iam/policy/p-1"]}`,
		},
		"a refusal of a cluster": {
			policyrelay.AuditRecord{ID: 11, Kind: policyrelay.AuditDenial, FirstAt: noon, LastAt: noon, Count: 1, Subject: "grn:acme/iam/operator/one", Action: "iam:org.read", Resource: org, Outcome: "deny"},
			`{"id":"rule-record-11","at":"2027-01-01T12:00:00Z","who":{"kind":"machine","grn":"grn:acme/iam/operator/one"},"kind":"organization","event":"iam:org.read","item":{"grn":"` + org + `"},"result":"denied","count":1,"lastAt":"2027-01-01T12:00:00Z","undoable":false}`,
		},
		"a refusal of another service's caller": {
			policyrelay.AuditRecord{ID: 13, Kind: policyrelay.AuditDenial, FirstAt: noon, LastAt: noon, Count: 1, Service: "sandbox", Subject: "grn:acme/sandbox/caller/one", Action: "sandbox:box.open", Resource: "grn:acme/sandbox/box/b", Outcome: "deny"},
			`{"id":"rule-record-13","at":"2027-01-01T12:00:00Z","who":{"kind":"unknown","grn":"grn:acme/sandbox/caller/one"},"kind":"organization","event":"sandbox:box.open","item":{"grn":"grn:acme/sandbox/box/b"},"result":"denied","count":1,"lastAt":"2027-01-01T12:00:00Z","undoable":false,"service":"sandbox"}`,
		},
		"a message that was refused, by another organization's guardrail and by its own": {
			policyrelay.AuditRecord{ID: 14, Kind: policyrelay.AuditDenial, FirstAt: noon, LastAt: noon, Count: 1, Subject: ada, Action: "iam:message.send", Resource: bob, Outcome: "deny", PolicyIDs: []string{"grn:root/iam/org/other/grn:other/iam/policy/theirs", org + "/grn:acme/iam/policy/ours"}},
			`{"id":"rule-record-14","at":"2027-01-01T12:00:00Z","who":{"kind":"person","grn":"` + ada + `","name":"Ada"},"kind":"mail","event":"iam:message.send","result":"denied","count":1,"lastAt":"2027-01-01T12:00:00Z","undoable":false,"rules":["another-organization","` + org + `/grn:acme/iam/policy/ours"]}`,
		},
		"the refusals of a day that were only counted": {
			policyrelay.AuditRecord{ID: 12, Kind: policyrelay.AuditDenialOverflow, FirstAt: noon, LastAt: noon, Count: 900, Day: noon.Add(-12 * time.Hour)},
			`{"id":"rule-record-12","at":"2027-01-01T00:00:00Z","who":{"kind":"unknown"},"kind":"organization","event":"refusals-not-kept","item":{"grn":"` + org + `"},"result":"denied","count":900,"lastAt":"2027-01-01T12:00:00Z","undoable":false}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, lines := export(t, &holding{records: []policyrelay.AuditRecord{c.record}}, names)

			assert.Equal(t, []string{c.want}, lines)
		})
	}
}

// TestExport_ALateAnswerIsWaitedForAndARefusalIsNot: a read that is out
// of reach, or that an older policy service does not know, is run again, and one that is refused ends the making.
func TestExport_ALateAnswerIsWaitedForAndARefusalIsNot(t *testing.T) {
	late := errorx.New(errorx.KindDeadlineExceeded, "late")
	away := errorx.New(errorx.KindUnavailable, "away")
	old := errorx.New(errorx.KindUnimplemented, "old")
	h := &holding{fails: []error{late, away, old}, versions: []policyrelay.ExportedVersion{versionOf("a", 1, policyrelay.Body{Kind: policyrelay.KindPermit})}}

	rules, _ := export(t, h, nil)

	assert.Len(t, rules, 1)

	h = &holding{fails: []error{errorx.New(errorx.KindPermissionDenied, "no")}}
	err := policyrelay.NewExport(h, called{}).WriteExport(context.Background(), grn.Org("acme"), &written{files: map[string]*bytes.Buffer{}})
	assert.True(t, errorx.IsKind(err, errorx.KindPermissionDenied), "got %v", err)
}
