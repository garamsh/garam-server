package integration_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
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
	// refuse names the pages whose restriction the service refuses for good.
	refuse map[string]bool
}

func (s *orderSender) Send(_ context.Context, _ int64, entries []policyfeed.Entry) ([]policyfeed.Refusal, error) {
	for _, e := range entries {
		s.calls = append(s.calls, "entity "+e.Entity.ID)
	}
	return nil, nil
}

func (s *orderSender) SendDocumentAccess(_ context.Context, access []policyfeed.DocumentAccess) ([]policyfeed.DocumentAccessRefusal, error) {
	var refused []policyfeed.DocumentAccessRefusal
	for _, a := range access {
		if a.Kind == policyfeed.DocumentRestrict && s.refuse[a.Doc] {
			refused = append(refused, policyfeed.DocumentAccessRefusal{Access: a, Code: "InvalidArgument", Reason: "refused"})
			continue
		}
		s.calls = append(s.calls, a.Kind+" "+a.Doc)
	}
	return refused, nil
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

// pages inserts n listed-only pages of one organization and returns
// their ids.
func orderPages(t *testing.T, p *pgxpool.Pool, org string, n int) []string {
	t.Helper()
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'order', now(), now())`, org)
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("c0000000-0000-0000-0000-%012d", i+1)
		execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position, listed_only)
			VALUES ($1, $2, 'Secret', 'page', 'grn:root/iam/user/ada', 'grn:root/iam/user/ada', 0, $3, true)`,
			ids[i], org, fmt.Sprintf("a%05d", i))
	}
	return ids
}

// TestPolicyDelivery_NoPageIsSentBeforeItsRestrictionAcrossBatches holds
// that, where a pass is cut at the batch limit, every restriction still
// goes before any page: more pages than a batch holds are restricted,
// and the entities sort among the restrictions by name.
func TestPolicyDelivery_NoPageIsSentBeforeItsRestrictionAcrossBatches(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	_, err := policyfeedpg.New(p).Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })

	const org = "grn:root/iam/org/order"
	pages := orderPages(t, p, org, policyfeed.BatchLimit+100)

	sender := &orderSender{}
	for range 10 {
		result, err := policyfeedpg.NewStore(p).Deliver(ctx, policyfeed.BatchLimit, sender)
		require.NoError(t, err)
		if result.Marks == 0 {
			break
		}
	}
	restricted := map[string]bool{}
	entities := 0
	for _, c := range sender.calls {
		switch {
		case strings.HasPrefix(c, policyfeed.DocumentRestrict+" "):
			restricted[c[strings.LastIndex(c, "/")+1:]] = true
		case strings.HasPrefix(c, "entity ") && strings.Contains(c, "/document/"):
			entities++
			assert.True(t, restricted[c[strings.LastIndex(c, "/")+1:]], "a page is sent before its restriction: %s", c)
		}
	}
	assert.Len(t, restricted, len(pages), "every restriction is sent")
	assert.Equal(t, len(pages), entities, "every page is sent")
}

// TestPolicyDelivery_ARefusedRestrictionWithholdsItsPageAndStopsNoOther
// holds that a restriction the service refuses for good is set aside,
// that its page's entity is not sent, and that another page and an
// organization's entity are still delivered.
func TestPolicyDelivery_ARefusedRestrictionWithholdsItsPageAndStopsNoOther(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	_, err := policyfeedpg.New(p).Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })

	const org = "grn:root/iam/org/order"
	pages := orderPages(t, p, org, 2)

	sender := &orderSender{}
	_, err = policyfeedpg.NewStore(p).Deliver(ctx, policyfeed.BatchLimit, &refusing{orderSender: sender, page: pages[0]})
	require.NoError(t, err)

	var entityMarks, setAside int
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM policy_outbox
		WHERE entity_type = 'Iam::Document' AND entity_id LIKE '%' || $1`, pages[0]).Scan(&entityMarks))
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM policy_outbox
		WHERE entity_type = 'Iam::DocumentAccess' AND entity_id LIKE 'restrict %' || $1
		AND set_aside_at IS NOT NULL AND set_aside_code <> ''`, pages[0]).Scan(&setAside))
	assert.Equal(t, 1, entityMarks, "the withheld page's mark is kept pending")
	assert.Equal(t, 1, setAside, "the refused restriction is set aside with its code")
	for _, c := range sender.calls {
		assert.False(t, strings.HasSuffix(c, pages[0]), "nothing of the refused page is sent: %s", c)
	}
	assert.Contains(t, strings.Join(sender.calls, "\n"), "entity grn:", "the rest of the pass is delivered")
	sent := false
	for _, c := range sender.calls {
		sent = sent || (strings.HasPrefix(c, "entity ") && strings.HasSuffix(c, "/document/"+pages[1]))
	}
	assert.True(t, sent, "the other page is delivered: %v", sender.calls)

	// A later pass leaves the withheld page where it is, not read again.
	sender.calls = nil
	_, err = policyfeedpg.NewStore(p).Deliver(ctx, policyfeed.BatchLimit, &refusing{orderSender: sender, page: pages[0]})
	require.NoError(t, err)
	for _, c := range sender.calls {
		assert.False(t, strings.HasSuffix(c, pages[0]), "nothing of the refused page is sent: %s", c)
	}
}

// refusing refuses the restriction of one page for good.
type refusing struct {
	*orderSender
	page string
}

func (r *refusing) SendDocumentAccess(ctx context.Context, access []policyfeed.DocumentAccess) ([]policyfeed.DocumentAccessRefusal, error) {
	r.refuse = map[string]bool{}
	for _, a := range access {
		if strings.HasSuffix(a.Doc, r.page) {
			r.refuse[a.Doc] = true
		}
	}
	return r.orderSender.SendDocumentAccess(ctx, access)
}
