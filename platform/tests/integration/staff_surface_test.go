package integration_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	garamapi "github.com/garamsh/garam/api"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// orgRoutes are the routes of one organization's that the api serves, as
// "METHOD path".
func orgRoutes(t *testing.T) []string {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `yaml:"operationId"`
		} `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(garamapi.OpenAPI, &doc))
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "oapi-codegen.yaml"))
	require.NoError(t, err)
	var config struct {
		Output struct {
			Exclude []string `yaml:"exclude-operation-ids"`
		} `yaml:"output-options"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &config))
	var out []string
	for path, methods := range doc.Paths {
		assert.NotContains(t, path, "/staff/", "the contract has none of the routes staff read by")
		for method, op := range methods {
			if op.OperationID != "" && strings.Contains(path, "{org}") && !slices.Contains(config.Output.Exclude, op.OperationID) {
				out = append(out, strings.ToUpper(method)+" "+path)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Being one of garam's staff opens no route but theirs: each other route
// of an organization answers them what it answers a stranger, whatever an
// owner allowed, and nothing the organization wrote is in an answer.
func TestStaff_OpenNoOtherRoute(t *testing.T) {
	ctx := context.Background()
	sealed := newSealedWorld(t, "staffsurface")
	w := staffWorldOf(t, sealed.registrationWorld)
	tokens := map[string]string{}
	person := func(name string) grn.GRN {
		g, err := user.NewGRN()
		require.NoError(t, err)
		require.NoError(t, w.users.Create(ctx, user.New(g, name)))
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(g, 24*time.Hour)))
		tokens[name] = token
		return g
	}
	gina := person("gina")
	person("ivy")
	execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'view', $3)`, sealed.page, w.team.String(), w.owner.String())

	keys := newServeKeys(t)
	keys.env["GARAM_STAFF_READERS"] = gina.String()
	keys.env["GARAM_SEAL_WORDS"] = "true"
	addr, _ := serving(t, "api", keys)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// What the reads must be asked with.
	queries := url.Values{
		"with": {w.owner.String()}, "subject": {sealed.keeper.String()}, "assignee": {w.owner.String()}, "id": {w.owner.Identifier}, "q": {secret},
		"from": {"2026-01-01"}, "to": {"2026-01-02"}, "format": {"markdown"}, "action": {"iam:GetOrg"}, "reference": {"a/b:1"},
	}.Encode()
	ask := func(who, method, path string) (int, string) {
		req, err := http.NewRequestWithContext(ctx, method, "http://"+addr+path, strings.NewReader("{}"))
		require.NoError(t, err)
		if method == http.MethodGet {
			req.Body = http.NoBody
			req.URL.RawQuery = queries
		}
		req.Header.Set("Garam-Contract-Version", "operation-authority.v1")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "garam_session", Value: tokens[who]})
		res, err := client.Do(req)
		require.NoError(t, err, method+" "+path)
		defer func() { _ = res.Body.Close() }()
		said, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, string(said)
	}

	real := map[string]string{
		"org": w.org.Identifier, "node": sealed.page, "page": sealed.page, "task": w.task.Identifier, "group": w.team.Identifier, "project": w.project.Identifier,
		"bot": sealed.keeper.Identifier, "member": w.owner.Identifier, "version": "1",
	}
	param := regexp.MustCompile(`{(\w+)}`)
	routes := orgRoutes(t)
	require.Greater(t, len(routes), 300)
	for _, granted := range []bool{false, true} {
		if granted {
			w.allow(t, w.owner)
			code, said := ask("gina", http.MethodGet, "/v1/staff/orgs/"+w.org.Identifier+"/documents/"+sealed.page)
			require.Equal(t, http.StatusOK, code, said)
			require.Contains(t, said, secret, "by their own route they read it")
		}
		for _, route := range routes {
			method, path, _ := strings.Cut(route, " ")
			path = param.ReplaceAllStringFunc(path, func(name string) string {
				if value, ok := real[strings.Trim(name, "{}")]; ok {
					return value
				}
				return "00000000-0000-4000-8000-000000000000"
			})
			code, said := ask("gina", method, path)
			strangers, told := ask("ivy", method, path)
			if method == http.MethodGet {
				t.Log(granted, route, code, strings.TrimSpace(said))
				assert.NotEqual(t, http.StatusBadRequest, code, "%s was asked wrongly: %s", route, said)
			}
			assert.GreaterOrEqual(t, code, http.StatusBadRequest, route)
			assert.Equal(t, strangers, code, route)
			assert.Equal(t, told, said, route)
			assert.NotContains(t, said, secret, route)
		}
	}
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM staff_reads`))
}
