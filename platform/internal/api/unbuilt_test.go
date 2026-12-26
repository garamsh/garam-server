package api_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	apigen "github.com/garamsh/garam-server/platform/api"
)

// A client reads an operation this server does not build as one the
// server does not have: 404, and no problem body to read a detail or a
// kind from.
func TestNotBuilt_AnswersAsAPathTheListenerDoesNotServe(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(pinnedModuleDir(t, "github.com/garamsh/garam/api"), "openapi.yaml"))
	require.NoError(t, err)
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &spec))
	handler := apigen.Handler(newFixture(t).server)
	unbuilt := unbuiltOperations(t)
	parameter := regexp.MustCompile(`\{[^}]+\}`)

	asked := 0
	for path, operations := range spec.Paths {
		for method, value := range operations {
			operation, ok := value.(map[string]any)
			if !ok {
				continue
			}
			id, _ := operation["operationId"].(string)
			if !slices.Contains(unbuilt, id) {
				continue
			}
			asked++
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(strings.ToUpper(method), versioned(parameter.ReplaceAllString(path, "x")), nil))
			// A POST of /skills/public reads as one to the skill
			// named public, which takes none, as on a server of
			// before the route.
			status, body := http.StatusNotFound, "404 page not found\n"
			if id == "addPublicSkill" {
				status, body = http.StatusMethodNotAllowed, "Method Not Allowed\n"
			}
			assert.Equal(t, status, rec.Code, id)
			assert.Equal(t, body, rec.Body.String(), id)
		}
	}
	assert.Equal(t, len(unbuilt), asked, "the specification names each of them")
}
