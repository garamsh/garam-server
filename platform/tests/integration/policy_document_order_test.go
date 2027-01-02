package integration_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
)

// orderSender records, in the order the pass made them, what the pass
// sent: an entity as "entity <id>", one that is gone as "gone <id>", a
// page's access as "<kind> <doc>".
type orderSender struct {
	policyfeed.Sender
	calls []string
	// refuse names the pages whose restriction the service refuses for good.
	refuse map[string]bool
}

func (s *orderSender) Send(_ context.Context, _ int64, entries []policyfeed.Entry) ([]policyfeed.Refusal, error) {
	for _, e := range entries {
		word := "entity "
		if e.State == nil {
			word = "gone "
		}
		s.calls = append(s.calls, word+e.Entity.ID)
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
	for range 20 {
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

// refusedWorld is a feed with nothing pending, an organization whose
// page top holds the page under, and beside them the page other; top is
// shared with kim, who edits it, and the service refuses its restriction
// for good.
func refusedWorld(t *testing.T) (p *pgxpool.Pool, sender *refusing, pass func() policyfeed.Result) {
	t.Helper()
	ctx := context.Background()
	p = pool(t)
	truncate(t, p)
	_, err := policyfeedpg.New(p).Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'order', now(), now())`, refusedOrg)
	for _, page := range []struct {
		id, position string
		parent       any
	}{{refusedTop, "a", nil}, {refusedUnder, "a", refusedTop}, {refusedOther, "b", nil}} {
		execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position, parent_id)
			VALUES ($1, $2, 'Page', 'page', $3, $3, 0, $4, $5)`, page.id, refusedOrg, refusedKim, page.position, page.parent)
	}
	execSQL(t, p, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'edit', $2)`, refusedTop, refusedKim)
	sender = &refusing{orderSender: &orderSender{}, page: refusedTop}
	pass = func() policyfeed.Result {
		t.Helper()
		sender.calls = nil
		result, err := policyfeedpg.NewStore(p).Deliver(ctx, policyfeed.BatchLimit, sender)
		require.NoError(t, err)
		return result
	}
	pass()
	require.Contains(t, sender.calls, "entity "+refusedDoc(refusedTop), "the control: the service holds the page")
	require.Contains(t, sender.calls, "entity "+refusedDoc(refusedUnder))
	return p, sender, pass
}

const (
	refusedOrg   = "grn:root/iam/org/order"
	refusedKim   = "grn:root/iam/user/kim"
	refusedTop   = "c0000000-0000-0000-0000-000000000001"
	refusedUnder = "c0000000-0000-0000-0000-000000000002"
	refusedOther = "c0000000-0000-0000-0000-000000000003"
)

func refusedDoc(id string) string { return "grn:order/iam/document/" + id }

// TestPolicyDelivery_ARefusedRestrictionShutsItsPageAndWhatIsUnderIt
// holds the closed side of ADR-0373 decision 8: where the service refuses
// a restriction for good, the page and the pages under it are taken out
// of the service, which denies them to everyone, the refusal is kept with
// its code, and the pages beside them go on being delivered.
func TestPolicyDelivery_ARefusedRestrictionShutsItsPageAndWhatIsUnderIt(t *testing.T) {
	p, sender, pass := refusedWorld(t)
	execSQL(t, p, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, refusedTop)
	execSQL(t, p, `SELECT policy_outbox_mark('Iam::Document', $1)`, refusedDoc(refusedOther))

	result := pass()
	require.Len(t, result.DocumentSetAside, 1, "the pass says what was refused")
	assert.Equal(t, refusedDoc(refusedTop), result.DocumentSetAside[0].Access.Doc)
	assert.Contains(t, sender.calls, "gone "+refusedDoc(refusedTop), "the page is taken out in the same pass")
	assert.Contains(t, sender.calls, "entity "+refusedDoc(refusedOther), "the page beside it is delivered")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM policy_outbox
		WHERE entity_id = 'restrict `+refusedDoc(refusedTop)+`' AND set_aside_code <> ''`), "the refusal is kept with its code")
	gone := sender.calls
	pass()
	gone = append(gone, sender.calls...)
	assert.Contains(t, gone, "gone "+refusedDoc(refusedUnder), "and so is what is under it")
	assert.Zero(t, pass().Marks, "a restriction set aside is not tried again by itself")

	// A page made or moved under it is shut with it, and one that leaves
	// comes back.
	execSQL(t, p, `UPDATE cowork_nodes SET parent_id = $1 WHERE id = $2`, refusedTop, refusedOther)
	pass()
	assert.Contains(t, sender.calls, "gone "+refusedDoc(refusedOther), "a page moved under it is shut")
	execSQL(t, p, `UPDATE cowork_nodes SET parent_id = NULL WHERE id = $1`, refusedOther)
	pass()
	assert.Contains(t, sender.calls, "entity "+refusedDoc(refusedOther), "one moved out is fed again")
}

// TestPolicyDelivery_ARefusedRestrictionHoldsBackNoShareTakenBack holds
// that a share lowered or taken back is delivered while the restriction
// of its page is refused, in the pass that refuses it and after.
func TestPolicyDelivery_ARefusedRestrictionHoldsBackNoShareTakenBack(t *testing.T) {
	p, sender, pass := refusedWorld(t)
	share := policyfeed.DocumentShare + " " + refusedDoc(refusedTop)
	execSQL(t, p, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, refusedTop)
	execSQL(t, p, `UPDATE cowork_shares SET role = 'view'`)
	pass()
	assert.Contains(t, sender.calls, share, "lowered in the pass that is refused")
	pass()
	execSQL(t, p, `DELETE FROM cowork_shares`)
	pass()
	assert.Contains(t, sender.calls, share, "taken back while it is set aside")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM policy_outbox WHERE entity_id LIKE 'share %'`), "none is left pending")
}

// TestPolicyDelivery_APageComesBackOnceItsRefusedRestrictionIsTaken holds
// that the page and what is under it are fed again once the restriction
// is sent anew and taken, after the forbid, and once it is lifted.
func TestPolicyDelivery_APageComesBackOnceItsRefusedRestrictionIsTaken(t *testing.T) {
	for name, again := range map[string]string{
		"sent anew": `SELECT policy_outbox_mark('Iam::DocumentAccess', 'restrict ` + refusedDoc(refusedTop) + `')`,
		"lifted":    `UPDATE cowork_nodes SET listed_only = false WHERE id = '` + refusedTop + `'`,
	} {
		t.Run(name, func(t *testing.T) {
			p, sender, pass := refusedWorld(t)
			execSQL(t, p, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, refusedTop)
			pass()
			pass()
			sender.page = "none"
			execSQL(t, p, again)
			pass()
			restrict := slices.Index(sender.calls, policyfeed.DocumentRestrict+" "+refusedDoc(refusedTop))
			require.GreaterOrEqual(t, restrict, 0, "%v", sender.calls)
			for _, id := range []string{refusedTop, refusedUnder} {
				fed := slices.Index(sender.calls, "entity "+refusedDoc(id))
				require.GreaterOrEqual(t, fed, 0, "%v", sender.calls)
				assert.Equal(t, name == "sent anew", fed > restrict, "a forbid put on goes first, and one taken off last: %v", sender.calls)
			}
		})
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

// orderWorld is a feed with nothing pending and the organization order,
// and a pass over it of at most limit marks.
func orderWorld(t *testing.T) (p *pgxpool.Pool, sender *placeSender, pass func(limit int) policyfeed.Result) {
	t.Helper()
	ctx := context.Background()
	p = pool(t)
	truncate(t, p)
	_, err := policyfeedpg.New(p).Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = policyfeedpg.New(p).Stop(ctx) })
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'order', now(), now())`, refusedOrg)
	sender = &placeSender{orderSender: &orderSender{}, under: map[string]string{}}
	return p, sender, func(limit int) policyfeed.Result {
		t.Helper()
		sender.calls = nil
		result, err := policyfeedpg.NewStore(p).Deliver(ctx, limit, sender)
		require.NoError(t, err)
		return result
	}
}

// orderPage makes a page under parent, or at the top where that is nil.
func orderPage(t *testing.T, p *pgxpool.Pool, id string, parent any) {
	t.Helper()
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position, parent_id)
		VALUES ($1::uuid, $2, 'Page', 'page', $3, $3, 0, $1::text, $4)`, id, refusedOrg, refusedKim, parent)
}

// placeSender is an orderSender that keeps what each page was last sent
// under, and runs meanwhile once, as it is sent a page's access.
type placeSender struct {
	*orderSender
	under     map[string]string
	meanwhile func()
}

func (s *placeSender) Send(ctx context.Context, sequence int64, entries []policyfeed.Entry) ([]policyfeed.Refusal, error) {
	for _, e := range entries {
		if e.Entity.Type == "Iam::Document" && e.State != nil {
			s.under[e.Entity.ID] = e.State.Parents[0].ID
		}
	}
	return s.orderSender.Send(ctx, sequence, entries)
}

func (s *placeSender) SendDocumentAccess(ctx context.Context, access []policyfeed.DocumentAccess) ([]policyfeed.DocumentAccessRefusal, error) {
	if do := s.meanwhile; do != nil {
		s.meanwhile = nil
		do()
	}
	return s.orderSender.SendDocumentAccess(ctx, access)
}

// TestPolicyDelivery_ALiftIsSentAfterThePagesAndShares holds that a page
// that stops being listed as it moves under another is moved before its
// forbid is taken off, in one batch and where the batch is cut.
func TestPolicyDelivery_ALiftIsSentAfterThePagesAndShares(t *testing.T) {
	for _, limit := range []int{1, policyfeed.BatchLimit} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			p, sender, pass := orderWorld(t)
			orderPage(t, p, refusedTop, nil)
			orderPage(t, p, refusedOther, nil)
			execSQL(t, p, `UPDATE cowork_nodes SET listed_only = true`)
			pass(policyfeed.BatchLimit)

			execSQL(t, p, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'edit', $2)`, refusedOther, refusedKim)
			execSQL(t, p, `UPDATE cowork_nodes SET listed_only = false, parent_id = $1 WHERE id = $2`, refusedTop, refusedOther)
			var calls []string
			for range 30 {
				if pass(limit).Marks == 0 {
					break
				}
				calls = append(calls, sender.calls...)
			}
			lift := slices.Index(calls, policyfeed.DocumentRestrict+" "+refusedDoc(refusedOther))
			moved := slices.Index(calls, "entity "+refusedDoc(refusedOther))
			share := slices.Index(calls, policyfeed.DocumentShare+" "+refusedDoc(refusedOther))
			require.GreaterOrEqual(t, moved, 0, "%v", calls)
			require.GreaterOrEqual(t, share, 0, "%v", calls)
			assert.Greater(t, lift, moved, "%v", calls)
			assert.Greater(t, lift, share, "%v", calls)
		})
	}
}

// TestPolicyDelivery_APageIsSentAfterThePendingPagesAboveIt holds that no
// page is sent under one that is yet to be moved itself, whatever their
// names and wherever the batch is cut, and that the smallest batch gets
// through a deep tree.
func TestPolicyDelivery_APageIsSentAfterThePendingPagesAboveIt(t *testing.T) {
	const depth = 6
	id := func(n int) string { return fmt.Sprintf("c0000000-0000-0000-0000-%012d", depth-n) }
	for _, limit := range []int{1, 2, policyfeed.BatchLimit} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			p, sender, pass := orderWorld(t)
			orderPage(t, p, id(0), nil)
			for n := 1; n < depth; n++ {
				orderPage(t, p, id(n), id(n-1))
			}
			var sent []string
			for range 50 {
				if pass(limit).Marks == 0 {
					break
				}
				for _, c := range sender.calls {
					if doc, ok := strings.CutPrefix(c, "entity grn:order/iam/document/"); ok {
						sent = append(sent, doc)
					}
				}
			}
			want := make([]string, depth)
			for n := range want {
				want[n] = id(n)
			}
			assert.Equal(t, want, sent, "from the top down, each once")
			assert.Zero(t, countRows(t, p, `SELECT count(*) FROM policy_outbox`))
		})
	}
}

// TestPolicyDelivery_WhoIsListedIsSentBeforeAPage holds that somebody
// taken off a list is out of it before a page comes under it, where the
// batch is cut between the two.
func TestPolicyDelivery_WhoIsListedIsSentBeforeAPage(t *testing.T) {
	p, sender, pass := orderWorld(t)
	orderPage(t, p, refusedTop, nil)
	orderPage(t, p, refusedOther, nil)
	execSQL(t, p, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, refusedTop)
	execSQL(t, p, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'view', $2)`, refusedTop, refusedKim)
	pass(policyfeed.BatchLimit)
	require.Zero(t, countRows(t, p, `SELECT count(*) FROM policy_outbox`))

	execSQL(t, p, `UPDATE cowork_nodes SET parent_id = $1 WHERE id = $2`, refusedTop, refusedOther)
	execSQL(t, p, `DELETE FROM cowork_shares`)
	pass(1)
	assert.Equal(t, []string{"gone " + refusedKim}, sender.calls, "no table holds kim, whose mark goes first")
	pass(1)
	assert.Equal(t, []string{"entity " + refusedDoc(refusedOther)}, sender.calls)
}

// TestPolicyDelivery_APassSendsWhatItsMarksWereReadWith holds that a page
// moved while a pass is under way is sent where it was: where it is now
// may be under a page whose own mark the pass does not hold.
func TestPolicyDelivery_APassSendsWhatItsMarksWereReadWith(t *testing.T) {
	p, sender, pass := orderWorld(t)
	orderPage(t, p, refusedTop, nil)
	orderPage(t, p, refusedUnder, nil)
	orderPage(t, p, refusedOther, nil)
	execSQL(t, p, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, refusedTop)
	sender.meanwhile = func() {
		execSQL(t, p, `UPDATE cowork_nodes SET parent_id = $1 WHERE id = $2`, refusedTop, refusedUnder)
		execSQL(t, p, `UPDATE cowork_nodes SET parent_id = $1 WHERE id = $2`, refusedUnder, refusedOther)
	}
	pass(policyfeed.BatchLimit)
	require.Nil(t, sender.meanwhile, "the control: the pages moved during the pass")
	assert.Equal(t, refusedOrg, sender.under[refusedDoc(refusedOther)])
	pass(policyfeed.BatchLimit)
	assert.Equal(t, refusedDoc(refusedUnder), sender.under[refusedDoc(refusedOther)], "the next pass has the move")
}
