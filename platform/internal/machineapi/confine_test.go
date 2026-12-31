package machineapi_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam/lib/grn"
)

// TestConfineApps_AnInstanceReachesNoMachineRouteItsAppDoesNotList
// sends every operation api/machine.yaml declares as the connector's
// instance's token and as a bot's. The instance is refused on each
// (ADR-0192 decision 7, AUTH-4): its app lists the cluster-connection
// routes alone, which this router does not serve. The bot, the
// control, is refused by the boundary nowhere.
func TestConfineApps_AnInstanceReachesNoMachineRouteItsAppDoesNotList(t *testing.T) {
	const refused = "the caller's app does not reach this route"
	routes := machineRoutes(t, map[string]string{
		"bot":          botGRN("acme", "0a1b2c3d4e5f6071").String(),
		"instance":     "grn:acme/iam/instance/0000000000000001",
		"claim":        "c-1",
		"controller":   operatorGRN("acme").String(),
		"message":      "m-1",
		"ref":          "ref-1",
		"activation":   "00000000-0000-0000-0000-000000000001",
		"approval":     "00000000-0000-0000-0000-000000000002",
		"turn":         "00000000-0000-0000-0000-000000000003",
		"conversation": "00000000-0000-0000-0000-000000000004",
		"run":          "00000000-0000-0000-0000-000000000005",
	})
	middlewares := []machinegen.MiddlewareFunc{machineapi.ConfineApps, machineapi.RecoverPanics}
	srv := machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	instanceURL, instanceClient := serveTLS(t, srv, connectedGRN, middlewares...)
	botURL, botClient := serveTLS(t, srv, botGRN("acme", "0a1b2c3d4e5f6071"), middlewares...)

	for pattern, route := range routes {
		t.Run(pattern, func(t *testing.T) {
			status, body := send(t, instanceClient, route.method, instanceURL+route.path, "")
			assert.Equal(t, http.StatusForbidden, status)
			assert.Contains(t, body, refused)
			_, body = send(t, botClient, route.method, botURL+route.path, "")
			assert.NotContains(t, body, refused, "the control: a bot is not confined")
		})
	}
}

// TestConfineApps_AnInstanceReachesTheMachineOperationsItsAppLists
// holds that the confinement is read off the record and not off the
// caller's kind: an instance whose app lists `GET /identity` reaches
// it, and is still refused a route its app does not list.
func TestConfineApps_AnInstanceReachesTheMachineOperationsItsAppLists(t *testing.T) {
	listing := grn.New("acme", app.InstanceType, "00000000000000aa")
	instanceReach[listing] = machine.ReachOf([]string{http.MethodGet + " /identity"})
	t.Cleanup(func() { delete(instanceReach, listing) })
	middlewares := []machinegen.MiddlewareFunc{machineapi.ConfineApps, machineapi.RecoverPanics}
	srv := machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	base, client := serveTLS(t, srv, listing, middlewares...)

	status, body := send(t, client, http.MethodGet, base+"/identity", "")
	assert.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, listing.String())

	status, body = send(t, client, http.MethodPost, base+"/messages", "{}")
	assert.Equal(t, http.StatusForbidden, status)
	assert.Contains(t, body, "the caller's app does not reach this route")
}
