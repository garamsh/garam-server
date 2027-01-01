package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
)

// A table an operation names but no trigger watches would leave the
// operation with no line and fail nothing.
func TestRecordedOperations_EveryTableNamedHasItsTrigger(t *testing.T) {
	files, err := filepath.Glob("../../migrations/*.up.sql")
	require.NoError(t, err)
	trigger := regexp.MustCompile(`CREATE TRIGGER org_change_of_row [A-Z ]+?(?: OF \w+)? ON (\w+)`)
	watched := map[string]bool{}
	for _, file := range files {
		sql, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, m := range trigger.FindAllStringSubmatch(string(sql), -1) {
			watched[m[1]] = true
		}
	}
	require.NotEmpty(t, watched)
	for pattern, tables := range api.RecordedTables() {
		for _, table := range tables {
			assert.True(t, watched[table], "%s names %s, which no trigger watches", pattern, table)
		}
	}
}
