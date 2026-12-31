// Package dependabot_test reads .github/dependabot.yml against the
// generators platform/go.mod pins.
package dependabot_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
	"golang.org/x/mod/modfile"
)

const root = "../../../"

// The tools that generate nothing this repository commits. Every
// other tool directive is taken for a generator, so one added without a
// word here has to be ignored by Dependabot.
var writesNoStamp = []string{
	"github.com/garamsh/garam/garam-cli/cmd/garam",
	"github.com/go-gremlins/gremlins/cmd/gremlins",
	"github.com/loeffel-io/ls-lint/v2/cmd/ls_lint",
	"github.com/rhysd/actionlint/cmd/actionlint",
	"golang.org/x/tools/cmd/goimports",
	"mvdan.cc/sh/v3/cmd/shfmt",
}

type ignore struct {
	Name        string   `yaml:"dependency-name"`
	UpdateTypes []string `yaml:"update-types"`
}

type update struct {
	Ecosystem   string   `yaml:"package-ecosystem"`
	Directory   string   `yaml:"directory"`
	Directories []string `yaml:"directories"`
	Ignore      []ignore `yaml:"ignore"`
}

// held returns the dependencies the gomod entry over dir proposes no
// version of.
func held(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(root + ".github/dependabot.yml")
	require.NoError(t, err)
	var config struct {
		Updates []update `yaml:"updates"`
	}
	require.NoError(t, yaml.Unmarshal(data, &config))

	every := []string{"version-update:semver-major", "version-update:semver-minor", "version-update:semver-patch"}
	var names []string
	found := false
	for _, u := range config.Updates {
		if u.Ecosystem != "gomod" || (u.Directory != dir && !slices.Contains(u.Directories, dir)) {
			continue
		}
		found = true
		for _, i := range u.Ignore {
			if slices.Equal(slices.Sorted(slices.Values(i.UpdateTypes)), every) {
				names = append(names, i.Name)
			}
		}
	}
	require.True(t, found, "no gomod entry covers %s", dir)
	return names
}

// Dependabot runs no generator, so a bump of one arrives with the
// committed output of the old version and fails check-gen.
func TestDependabot_ProposesNoVersionOfAGenerator(t *testing.T) {
	data, err := os.ReadFile(root + "platform/go.mod")
	require.NoError(t, err)
	mod, err := modfile.Parse("go.mod", data, nil)
	require.NoError(t, err)
	require.NotEmpty(t, mod.Tool)

	names := held(t, "/platform")
	generators := 0
	for _, tool := range mod.Tool {
		if slices.Contains(writesNoStamp, tool.Path) {
			continue
		}
		generators++
		assert.True(t, slices.ContainsFunc(names, func(name string) bool {
			return tool.Path == name || strings.HasPrefix(tool.Path, name+"/")
		}), "Dependabot proposes versions of the generator %s", tool.Path)
	}
	require.NotZero(t, generators)

	// The runtime protoc-gen-go ships in raises the generator wherever
	// the workspace requires it.
	assert.Contains(t, held(t, "/lib/policy-sdk-go"), "google.golang.org/protobuf")
}
