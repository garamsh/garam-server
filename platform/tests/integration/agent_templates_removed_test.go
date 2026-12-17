package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000057_LeavesNoAgentTemplate holds that garam keeps no
// agent template of its own (ADR-0117): the table and the guard 000034
// wrote over it are gone. bots (agents before 000143), which every
// migration since 000004 builds on, is the control: it is still there,
// so what is missing is the template table and not a schema that
// failed to migrate.
func TestMigration000057_LeavesNoAgentTemplate(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	var table, guard, bots *string
	require.NoError(t, p.QueryRow(ctx,
		`SELECT to_regclass('agent_templates')::text, to_regproc('agent_templates_retired')::text,
		        to_regclass('bots')::text`).Scan(&table, &guard, &bots))
	assert.Nil(t, table, "agent_templates is gone")
	assert.Nil(t, guard, "its guard went with it")
	require.NotNil(t, bots)
	assert.Equal(t, "bots", *bots)
}
