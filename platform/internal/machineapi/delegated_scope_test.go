package machineapi_test

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	garamapi "github.com/garamsh/garam/api"
)

// servedVersion finds the version a route names where it refuses the
// one a request presents.
var servedVersion = regexp.MustCompile(`unsupported Garam-Contract-Version: .* (\S+)"`)

// scannedListener is one listener of the scan: the specification it
// serves, where it is reached, the origin a proof names, and the token
// with the key it is bound to.
type scannedListener struct {
	spec         []byte
	base, origin string
	client       *http.Client
	token        string
	key          *dpoptest.Key
}

// ask calls op with the listener's token and a proof of its key.
func (l scannedListener) ask(t *testing.T, op spectest.Operation) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(op.Method, l.base+op.Path, strings.NewReader("{}"))
	require.NoError(t, err)
	req.Header = op.Header.Clone()
	req.Header.Set("Authorization", dpop.TokenType+" "+l.token)
	path, _, _ := strings.Cut(op.Path, "?")
	claims := dpoptest.Claims(op.Method, l.origin+path, time.Now())
	claims["ath"] = dpop.TokenHash(l.token)
	req.Header.Set(dpop.Header, l.key.Sign(t, l.key.Header(t), claims))
	resp, err := l.client.Do(req)
	require.NoError(t, err, op.ID)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, string(raw)
}

// TestDelegatedToken_NoOperationServesOneItsScopeDoesNotName calls
// every operation of the machine listener's two specifications with a bot's
// delegated token asked for an action no route does. Each refuses it:
// as no caller of the route's, or as a token whose scope does not name
// the route's action (ADR-0374 decision 2). A route added later that
// takes the token and reads no scope answers something else and fails
// here.
func TestDelegatedToken_NoOperationServesOneItsScopeDoesNotName(t *testing.T) {
	const scopeOfNoRoute = "codehub:repo.read"
	unbuilt := unbuiltOperations(t)
	machine := serveDelegatedWith(t, deskSessions{}, false, quietPlaces{}, scopeOfNoRoute)
	cluster := serveDelegatedConnection(t, quietPlaces{})
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/garamsh/garam/bot/api").Output()
	require.NoError(t, err)
	clusterConnection, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)),
		"cluster-connection", "v1alpha1", "openapi.yaml"))
	require.NoError(t, err)

	for name, l := range map[string]scannedListener{
		"machine":            {garamapi.Machine, machine.base, mailboxOrigin, machine.client, machine.token, machine.key},
		"cluster connection": {clusterConnection, strings.TrimSuffix(cluster.base, "/cluster-connection/v1alpha1"), mailboxOrigin, cluster.client, cluster.tokenFor(t, scopeOfNoRoute), cluster.key},
	} {
		taken := 0
		for _, op := range spectest.Operations(t, l.spec, map[string]string{
			"bot": deskBot.String(), "Garam-Contract-Version": operator.ContractVersion,
		}) {
			// reportBotPresence asks no action of the token (ADR-0400).
			if op.Open || op.ID == "reportBotPresence" || slices.Contains(unbuilt, op.ID) {
				continue
			}
			resp, raw := l.ask(t, op)
			if named := servedVersion.FindStringSubmatch(raw); named != nil {
				op.Header.Set("Garam-Contract-Version", named[1])
				resp, raw = l.ask(t, op)
			}
			switch {
			case resp.StatusCode == http.StatusUnauthorized:
			case resp.StatusCode == http.StatusForbidden && strings.Contains(resp.Header.Get("WWW-Authenticate"), "insufficient_scope"):
				taken++
			default:
				assert.Failf(t, "the token was not refused for its scope", "%s: %s (%s %s) answered %d: %s",
					name, op.ID, op.Method, op.Path, resp.StatusCode, raw)
			}
		}
		assert.NotZero(t, taken, "control: some operation of the %s specification takes a delegated token", name)
	}
}
