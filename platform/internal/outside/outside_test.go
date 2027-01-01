package outside_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam/lib/grn"
)

func TestWriter_IsWhoeverWasNamedLastAndNobodyBefore(t *testing.T) {
	person := grn.New(grn.RootOwner, "user", "ada")
	outside.ByPerson(context.Background(), person)
	assert.Empty(t, outside.Writer(context.Background()))

	ctx := outside.WithWriter(context.Background())
	assert.Empty(t, outside.Writer(ctx))
	under := context.WithoutCancel(ctx)
	outside.ByPerson(ctx, person)
	assert.Equal(t, person.String(), outside.Writer(under), "a context made of it before reads it too")
	outside.ByRun(ctx, "run")
	assert.Equal(t, "run", outside.Writer(ctx))

	assert.Equal(t, outside.Kept, outside.Writer(outside.Passing(ctx)))
	assert.Equal(t, "run", outside.Writer(ctx), "the pass names itself alone")
}
