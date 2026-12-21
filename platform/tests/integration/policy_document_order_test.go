package integration_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
)

// orderSender records, in the order the pass made them, what the pass
// sent: an entity as "entity <id>", a page's access as "<kind> <doc>".
type orderSender struct {
	policyfeed.Sender
	calls []string
}

func (s *orderSender) Send(_ context.Context, _ int64, entries []policyfeed.Entry) ([]policyfeed.Refusal, error) {
	for _, e := range entries {
		s.calls = append(s.calls, "entity "+e.Entity.ID)
	}
	return nil, nil
}

func (s *orderSender) SendDocumentAccess(_ context.Context, access []policyfeed.DocumentAccess) error {
	for _, a := range access {
		s.calls = append(s.calls, a.Kind+" "+a.Doc)
	}
	return nil
}

// TestPolicyDelivery_ARestrictionIsSentBeforeThePageItShuts holds that a
// page made listed-only reaches the service after the forbid that shuts
// it, so the page is never held open for the length of a pass.
func TestPolicyDelivery_ARestrictionIsSentBeforeThePageItShuts(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	_, err := policyfeedpg.New(p).Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })

	const org, page = "grn:root/iam/org/order", "c0000000-0000-0000-0000-000000000001"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'order', now(), now())`, org)
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position, listed_only)
		VALUES ($1, $2, 'Secret', 'page', 'grn:root/iam/user/ada', 'grn:root/iam/user/ada', 0, 'a', true)`, page, org)

	sender := &orderSender{}
	_, err = policyfeedpg.NewStore(p).Deliver(ctx, policyfeed.BatchLimit, sender)
	require.NoError(t, err)

	restrict, entity := -1, -1
	for i, c := range sender.calls {
		switch {
		case strings.HasPrefix(c, policyfeed.DocumentRestrict+" ") && strings.HasSuffix(c, page):
			restrict = i
		case strings.HasPrefix(c, "entity ") && strings.HasSuffix(c, "/document/"+page):
			entity = i
		}
	}
	require.GreaterOrEqual(t, restrict, 0, "the restriction is sent: %v", sender.calls)
	require.GreaterOrEqual(t, entity, 0, "the page is sent: %v", sender.calls)
	assert.Less(t, restrict, entity, "the forbid goes before the page: %v", sender.calls)
}
