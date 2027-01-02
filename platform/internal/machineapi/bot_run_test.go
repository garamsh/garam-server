package machineapi_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam/lib/grn"
)

const standingRun, overRun = "0192d1f0-7c3e-7a51-9d6c-1b1c2b0f7a10", "0192d1f0-7c3e-7a51-9d6c-1b1c2b0f7a11"

// placedRuns are two runs of of at the instance at.
type placedRuns struct {
	botrun.Runs
	of, at grn.GRN
}

func (r placedRuns) Stands(_ context.Context, id string, bot, instance grn.GRN) (bool, error) {
	if bot != r.of || instance != r.at || id != standingRun && id != overRun {
		return false, botrun.ErrNotFound
	}
	return id == standingRun, nil
}

// automatedRuns are what automations that began runs allow, by the run.
type automatedRuns map[string]automation.Allow

func (a automatedRuns) AllowOfRun(_ context.Context, _ grn.GRN, run string) (*automation.Allow, error) {
	if allow, ok := a[run]; ok {
		return &allow, nil
	}
	return nil, nil
}

// TestGetBotRunState_AnswersTheInstanceTheBotIsPlacedOnAlone holds
// ADR-0475 decision 11: the connector asks of the runs of the bots on
// its own instance, and every other question has one answer.
func TestGetBotRunState_AnswersTheInstanceTheBotIsPlacedOnAlone(t *testing.T) {
	listing := grn.New("acme", app.InstanceType, "00000000000000ab")
	instanceReach[listing] = machine.ReachOf([]string{http.MethodGet + " /bots/{bot}/runs/{run}"})
	t.Cleanup(func() { delete(instanceReach, listing) })
	placed := bot.BotGRN("acme", "decl-a")
	server := func() *machineapi.Server {
		return machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	}
	path := func(g grn.GRN, run string) string { return "/bots/" + url.PathEscape(g.String()) + "/runs/" + run }
	base, client := serveTLS(t, server().WithBotRuns(placedRuns{of: placed, at: listing}, automatedRuns{}), listing, machineapi.ConfineApps)

	status, body := do(t, client, http.MethodGet, base+path(placed, standingRun))
	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"stands":true}`, body)
	status, body = do(t, client, http.MethodGet, base+path(placed, overRun))
	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"stands":false}`, body)

	for name, asked := range map[string]string{
		"a run never made":           path(placed, "0192d1f0-7c3e-7a51-9d6c-1b1c2b0f7a12"),
		"another bot":                path(bot.BotGRN("acme", "decl-b"), standingRun),
		"another organization's bot": path(bot.BotGRN("globex", "decl-a"), standingRun),
	} {
		status, body = do(t, client, http.MethodGet, base+asked)
		assert.Equal(t, http.StatusNotFound, status, "%s: %s", name, body)
	}
	status, _ = do(t, client, http.MethodGet, base+path(placed, "run"))
	assert.Equal(t, http.StatusBadRequest, status)

	base, client = serveTLS(t, server().WithBotRuns(placedRuns{of: placed, at: placed}, automatedRuns{}), placed, machineapi.ConfineApps)
	status, _ = do(t, client, http.MethodGet, base+path(placed, standingRun))
	assert.Equal(t, http.StatusNotFound, status, "a bot is no instance")

	base, client = serveTLS(t, server(), listing, machineapi.ConfineApps)
	status, _ = do(t, client, http.MethodGet, base+path(placed, standingRun))
	assert.Equal(t, http.StatusServiceUnavailable, status, "a listener with no runs says of none that it stands")
	base, client = serveTLS(t, server().WithBotRuns(placedRuns{of: placed, at: listing}, nil), listing, machineapi.ConfineApps)
	status, _ = do(t, client, http.MethodGet, base+path(placed, standingRun))
	assert.Equal(t, http.StatusServiceUnavailable, status, "nor one that cannot say what an automation allows")

	// Of a run that an automation began both lists are always there.
	base, client = serveTLS(t, server().WithBotRuns(placedRuns{of: placed, at: listing}, automatedRuns{
		standingRun: {Tools: []string{"list_mail"}, Outputs: []string{"chat", "todo"}}, overRun: {},
	}), listing, machineapi.ConfineApps)
	_, body = do(t, client, http.MethodGet, base+path(placed, standingRun))
	assert.JSONEq(t, `{"stands":true,"allow":{"tools":["list_mail"],"outputs":["chat","todo"]}}`, body)
	_, body = do(t, client, http.MethodGet, base+path(placed, overRun))
	assert.JSONEq(t, `{"stands":false,"allow":{"tools":[],"outputs":[]}}`, body)
}
