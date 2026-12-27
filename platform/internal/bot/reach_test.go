package bot_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/bot/api/declaration/v1alpha1/manifest"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// declaredBot is a Bot with permissions and a workspace of its own.
func declaredBot(t *testing.T, permissions string) json.RawMessage {
	t.Helper()
	if permissions != "" {
		permissions = `,"permissions":` + permissions
	}
	o, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},
			"workspaces":[{"name":"main","template":{"lifetime":"Bot"}}]` + permissions + `}}`))
	require.NoError(t, err)
	return o.JSON()
}

type handedPermissions struct {
	Internet string `json:"internet"`
	Egress   []struct {
		Host string `json:"host"`
	} `json:"egress"`
}

func handed(t *testing.T, r bot.Reach, object json.RawMessage) (string, []string) {
	t.Helper()
	out, err := r.HandOut(object)
	require.NoError(t, err)
	_, err = manifest.Parse(out)
	require.NoError(t, err, "what is handed out is an object the connector admits")
	var parsed struct {
		Spec struct {
			Permissions handedPermissions `json:"permissions"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(out, &parsed))
	hosts := []string{}
	for _, e := range parsed.Spec.Permissions.Egress {
		hosts = append(hosts, e.Host)
	}
	return parsed.Spec.Permissions.Internet, hosts
}

func TestReach_HandOut(t *testing.T) {
	org := []string{"b.example.com", "a.example.com"}
	for name, c := range map[string]struct {
		reach       bot.Reach
		permissions string
		internet    string
		hosts       []string
	}{
		"open leaves a bot as declared": {bot.Reach{Hosts: org}, `{"egress":[{"host":"c.example.com"}]}`,
			"", []string{"c.example.com"}},
		"listed gives a bot that names none all of them": {bot.Reach{Listed: true, Hosts: org}, "",
			"Listed", []string{"a.example.com", "b.example.com"}},
		"listed keeps a bot's own that are listed": {bot.Reach{Listed: true, Hosts: org},
			`{"egress":[{"host":"c.example.com"},{"host":"b.example.com"}]}`,
			"Listed", []string{"b.example.com"}},
		"listed with no overlap is none, not the whole list": {bot.Reach{Listed: true, Hosts: org},
			`{"egress":[{"host":"c.example.com"}]}`, "Listed", []string{}},
		"listed with no host is none": {bot.Reach{Listed: true}, "", "Listed", []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			internet, hosts := handed(t, c.reach, declaredBot(t, c.permissions))
			assert.Equal(t, c.internet, internet)
			assert.Equal(t, c.hosts, hosts)
		})
	}
}

func TestReach_HandOutLeavesAWorkspaceAlone(t *testing.T) {
	o, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace",
		"metadata":{"namespace":"team-a","name":"files"},"spec":{}}`))
	require.NoError(t, err)
	out, err := bot.Reach{Listed: true, Hosts: []string{"a.example.com"}}.HandOut(o.JSON())
	require.NoError(t, err)
	assert.Equal(t, string(o.JSON()), string(out))
}

func TestReach_HandsOutDifferently(t *testing.T) {
	object := declaredBot(t, `{"egress":[{"host":"a.example.com"}]}`)
	listed := bot.Reach{Listed: true, Hosts: []string{"a.example.com"}}
	for name, c := range map[string]struct {
		before, after bot.Reach
		want          bool
	}{
		"turned on":                {bot.Reach{}, listed, true},
		"turned off":               {listed, bot.Reach{}, true},
		"hosts while open":         {bot.Reach{}, bot.Reach{Hosts: []string{"a.example.com"}}, false},
		"a host the bot names not": {listed, bot.Reach{Listed: true, Hosts: []string{"a.example.com", "z.example.com"}}, false},
		"the bot's host taken out": {listed, bot.Reach{Listed: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := c.before.HandsOutDifferently(c.after, object)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestDeclare_RefusesABotThatStatesItsInternet(t *testing.T) {
	for _, internet := range []string{"Open", "Listed"} {
		_, _, err := bot.Declare(context.Background(), nil, nil, grn.GRN{}, "one",
			[]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"reviewer"},
			"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},"permissions":{"internet":"`+internet+`"}}}`), bot.Reach{})
		assert.ErrorIs(t, err, bot.ErrInternetStated)
		assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err))
	}
}

// reaching is a Bot whose tools, services and screen targets name
// servers and hosts, with agent spelled as given.
func reaching(t *testing.T, agent string) json.RawMessage {
	t.Helper()
	o, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":` + agent + `,"permissions":{
			"tools":[{"name":"hub"},{"name":"listed","server":"https://a.example.com:8443/mcp"},
				{"name":"own","server":"https://garam.example.org/mcp"},
				{"name":"other","server":"https://other.example.net/mcp"},
				{"name":"exchanged","server":"https://a.example.com/mcp",
					"federated":{"tokenURL":"https://other.example.net/token","audience":"x"}}],
			"services":[{"name":"codehub","server":"https://other.example.net","audience":"codehub","scope":["codehub:repo.read"]}]},
		"screenTargets":[{"kind":"browser","enabled":true,
			"hosts":[{"host":"a.example.com"},{"host":"other.example.net"}]}]}}`))
	require.NoError(t, err)
	return o.JSON()
}

func TestReach_HandOutLeavesOutWhatAListedBotDoesNotReach(t *testing.T) {
	r := bot.Reach{Listed: true, Hosts: []string{"a.example.com"}, Own: []string{"garam.example.org"}}
	object := reaching(t, `{"harness":"claude-code"}`)

	out, err := r.HandOut(object)
	require.NoError(t, err)
	_, err = manifest.Parse(out)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "other.example.net")
	var parsed struct {
		Spec struct {
			Permissions struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
				Services []any `json:"services"`
			} `json:"permissions"`
			ScreenTargets []struct {
				Hosts []struct {
					Host string `json:"host"`
				} `json:"hosts"`
			} `json:"screenTargets"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(out, &parsed))
	names := []string{}
	for _, tool := range parsed.Spec.Permissions.Tools {
		names = append(names, tool.Name)
	}
	assert.Equal(t, []string{"hub", "listed", "own"}, names, "no server, a listed one and garam's own stay")
	assert.Empty(t, parsed.Spec.Permissions.Services)
	require.Len(t, parsed.Spec.ScreenTargets, 1)
	require.Len(t, parsed.Spec.ScreenTargets[0].Hosts, 1)
	assert.Equal(t, "a.example.com", parsed.Spec.ScreenTargets[0].Hosts[0].Host)

	open, err := bot.Reach{Hosts: r.Hosts}.HandOut(object)
	require.NoError(t, err)
	assert.Equal(t, string(object), string(open), "open hands out all that is stored")
}

func TestReach_Admit(t *testing.T) {
	object := reaching(t, `{"harness":"claude-code"}`)
	require.NoError(t, bot.Reach{}.Admit(nil, object))

	err := bot.Reach{Listed: true, Hosts: []string{"a.example.com"}, Own: []string{"garam.example.org"}}.Admit(nil, object)
	assert.ErrorIs(t, err, bot.ErrServerUnlisted)
	assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err))
	assert.ErrorContains(t, err, `"other.example.net"`)

	assert.NoError(t, bot.Reach{Listed: true, Hosts: []string{"a.example.com", "other.example.net"},
		Own: []string{"garam.example.org"}}.Admit(nil, object))
}

// An entry the bot's declaration already holds stays writable once the
// list no longer holds its server; a new or re-pointed one does not.
func TestReach_AdmitKeepsWhatTheBotAlreadyHolds(t *testing.T) {
	r := bot.Reach{Listed: true, Hosts: []string{"a.example.com"}}
	of := func(model string, tools ...string) json.RawMessage {
		return json.RawMessage(`{"kind":"Bot","spec":{"agent":{"model":"` + model + `"},"permissions":{"tools":[` +
			strings.Join(tools, ",") + `]}}}`)
	}
	one := `{"name":"one","server":"https://one.example.net/mcp"}`
	two := `{"name":"two","server":"https://two.example.net/mcp",` +
		`"federated":{"tokenURL":"https://two.example.net/token"}}`
	held := of("m1", one, two)

	for name, next := range map[string]json.RawMessage{
		"one of two taken out": of("m1", two),
		"the model alone":      of("m2", one, two),
	} {
		require.NoError(t, r.Admit(held, next), name)
		out, err := r.HandOut(next)
		require.NoError(t, err)
		assert.NotContains(t, string(out), "example.net", name)
	}
	for name, next := range map[string]json.RawMessage{
		"a new entry":       of("m1", one, two, `{"name":"three","server":"https://one.example.net/mcp"}`),
		"another server":    of("m1", `{"name":"one","server":"https://elsewhere.example.net/mcp"}`, two),
		"another path":      of("m1", `{"name":"one","server":"https://one.example.net/other"}`, two),
		"another token URL": of("m1", one, strings.Replace(two, "/token", "/other", 1)),
	} {
		assert.ErrorIs(t, r.Admit(held, next), bot.ErrServerUnlisted, name)
	}
	assert.ErrorIs(t, r.Admit(nil, held), bot.ErrServerUnlisted, "a new bot")
}

// A confined Bot whose hosts are none of the organization's is handed
// an empty list, which reaches nothing (CONF-1).
func TestReach_HandOutToAConfinedBotWithNoListedHost(t *testing.T) {
	o := reaching(t, `{"harness":"claude-code"}`)
	var object map[string]any
	require.NoError(t, json.Unmarshal(o, &object))
	spec := object["spec"].(map[string]any)
	delete(spec, "screenTargets")
	spec["agent"].(map[string]any)["confined"] = true
	spec["permissions"] = map[string]any{"egress": []any{map[string]any{"host": "c.example.com"}}}
	raw, err := json.Marshal(object)
	require.NoError(t, err)

	out, err := bot.Reach{Listed: true, Hosts: []string{"a.example.com"}}.HandOut(raw)
	require.NoError(t, err)
	_, err = manifest.Parse(out)
	require.NoError(t, err, "the contract admits a confined Bot that reaches nothing")
	assert.Contains(t, string(out), `"internet":"Listed"`)
	assert.Contains(t, string(out), `"egress":[]`)
}
