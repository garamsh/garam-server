package cli_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
)

// TestDefaultClusterOperator_NamesAnOperatorBeforeItOpensTheDatabase
// holds that `garam default-cluster operator` refuses a GRN that is not
// an operator's, and a call without one, before it reads any
// configuration: the database write itself is held by the store's
// integration test.
func TestDefaultClusterOperator_NamesAnOperatorBeforeItOpensTheDatabase(t *testing.T) {
	t.Setenv("GARAM_DATABASE_URL", "")
	for name, arg := range map[string]string{
		"not a GRN":         "acme-operator",
		"a user's GRN":      "grn:acme/iam/user/ada",
		"an instance's GRN": "grn:acme/iam/instance/00000000000000ff",
	} {
		_, err := runRoot(t, "default-cluster", "operator", arg)
		require.Error(t, err, name)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), name+": %v", err)
	}
	_, err := runRoot(t, "default-cluster", "operator")
	assert.Error(t, err, "the operator is required")
}
