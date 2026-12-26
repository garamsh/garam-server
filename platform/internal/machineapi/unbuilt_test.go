package machineapi_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// unbuiltOperations are the operations of machine.yaml the generated
// server leaves out (api/machine-codegen.yaml).
func unbuiltOperations(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "machine-codegen.yaml"))
	require.NoError(t, err)
	var config struct {
		Output struct {
			Exclude []string `yaml:"exclude-operation-ids"`
		} `yaml:"output-options"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &config))
	return config.Output.Exclude
}
