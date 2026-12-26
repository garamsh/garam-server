package bot_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/bot/api/declaration/v1alpha1/manifest"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// declaredBot is a Bot with permissions, in the shape written before
// release 0.18.0: its template names a class.
func declaredBot(t *testing.T, permissions string) json.RawMessage {
	t.Helper()
	if permissions != "" {
		permissions = `,"permissions":` + permissions
	}
	o, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},
			"workspaces":[{"name":"main","template":{"class":"standard","lifetime":"Bot"}}]` + permissions + `}}`))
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
		"metadata":{"namespace":"team-a","name":"files"},"spec":{"class":"standard"}}`))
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
			"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},"permissions":{"internet":"`+internet+`"}}}`))
		assert.ErrorIs(t, err, bot.ErrInternetStated)
		assert.Equal(t, errorx.KindInvalidArgument, errorx.KindOf(err))
	}
}
