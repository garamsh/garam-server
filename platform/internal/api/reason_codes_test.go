package api_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	garamapi "github.com/garamsh/garam/api"
)

// reasonPackages are the packages whose refusals carry a reason to the
// browser listener, and the files of a package whose other `Reason*`
// constants name something else: the bot package's are availability's
// (ADR-0197). The engine's policy documents' are not among them: they
// reached HTTP only through the policy endpoints ADR-0174 removes.
var reasonPackages = []string{"../org", "../operator", "../policyfeed", "../bot/plugin_support.go", "../bot/route.go",
	"../livechannel", "../preview", "../mail/mail.go", "../authn", "../user",
	"../bot/agent_auth.go", "../bot/cluster_release.go", "other_site.go", "app_session.go",
	"../agentemail/unconfigured.go"}

// reasonConstants reads every `Reason*` string constant the reason
// packages declare, from their source, so a code added there is in this
// test without anyone listing it.
func reasonConstants(t *testing.T) []string {
	t.Helper()
	var codes []string
	for _, dir := range reasonPackages {
		files := []string{dir}
		if !strings.HasSuffix(dir, ".go") {
			var err error
			files, err = filepath.Glob(filepath.Join(dir, "*.go"))
			require.NoError(t, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
			require.NoError(t, err)
			for _, decl := range parsed.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.CONST {
					continue
				}
				for _, spec := range gen.Specs {
					value := spec.(*ast.ValueSpec)
					for i, name := range value.Names {
						if !strings.HasPrefix(name.Name, "Reason") || i >= len(value.Values) {
							continue
						}
						lit, ok := value.Values[i].(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							continue
						}
						code, err := strconv.Unquote(lit.Value)
						require.NoError(t, err)
						codes = append(codes, code)
					}
				}
			}
		}
	}
	slices.Sort(codes)
	return codes
}

// documentedReasons reads the codes openapi.yaml lists under
// `Error.reason`: every backticked snake_case word in its description.
// The specification is garam's, read from the github.com/garamsh/garam/api
// module at the version go.mod pins (ADR-0333).
func documentedReasons(t *testing.T) []string {
	t.Helper()
	raw := garamapi.OpenAPI
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Description string `yaml:"description"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &spec))
	description := spec.Components.Schemas["Error"].Properties["reason"].Description
	require.NotEmpty(t, description, "Error.reason is described")
	var codes []string
	for _, match := range regexp.MustCompile("`([a-z]+(?:_[a-z]+)+)`").FindAllStringSubmatch(description, -1) {
		codes = append(codes, match[1])
	}
	slices.Sort(codes)
	return codes
}

// unbuiltReasons is each code that operations not built yet alone raise,
// and one of those. The line goes as that is built.
var unbuiltReasons = map[string]string{
	"org_export_busy":         "prepareOrgExport",
	"org_export_limit":        "prepareOrgExport",
	"org_export_preparing":    "prepareOrgExport",
	"org_export_state":        "cancelOrgExport",
	"org_export_unconfigured": "prepareOrgExport",
	"slack_account_taken":     "completeSlackLink",
	"slack_channel_not_found": "giveBotSlackChannel",
	"slack_channel_shared":    "giveBotSlackChannel",
	"slack_denied":            "completeSlackLink",
	"slack_link_expired":      "completeSlackLink",
	"slack_linked":            "startSlackLink",
	"slack_no_answer":         "completeSlackLink",
	"slack_not_connected":     "listSlackChannels",
	"slack_not_given":         "setSlackChannelUnnamed",
	"slack_other_workspace":   "completeSlackLink",
	// These three are of connecting a workspace, which is built together
	// with the links to it.
	"slack_connected":       "completeSlackLink",
	"slack_enterprise":      "completeSlackLink",
	"slack_workspace_taken": "completeSlackLink",
	"staff_grant_over":      "changeStaffAccess",
}

// TestReasonCodes_AreTheOnesTheSpecificationLists holds the reason
// constants the server raises and the codes api/openapi.yaml documents
// to one set, in both directions: a constant added without its line in
// the specification fails, and so does a documented code nothing
// raises but those of [unbuiltReasons]. Each side is read non-empty
// first, so an empty pair cannot pass as agreeing.
func TestReasonCodes_AreTheOnesTheSpecificationLists(t *testing.T) {
	constants := reasonConstants(t)
	documented := documentedReasons(t)
	require.NotEmpty(t, constants)
	require.NotEmpty(t, documented)

	unbuilt := unbuiltOperations(t)
	for code, operation := range unbuiltReasons {
		assert.Contains(t, unbuilt, operation, "%s is raised by an operation that is built", code)
		assert.NotContains(t, constants, code)
		constants = append(constants, code)
	}
	slices.Sort(constants)
	assert.Equal(t, constants, documented)
}
