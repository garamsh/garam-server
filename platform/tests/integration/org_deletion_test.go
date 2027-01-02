package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/orgservice"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestOrgDeletion_AnOrderStaysWithWhoPlacedIt deletes a maker that holds
// an order of another person and one placed for itself: the first is read
// as it was, asks nothing of anybody, and is no order of an organization
// that takes the identifier later; the second goes.
func TestOrgDeletion_AnOrderStaysWithWhoPlacedIt(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "ordermaker")
	store := productpg.New(w.pool, keySpace(t, w.pool))
	maker, orderer := w.owner.String(), grnOf("user", "orderer").String()
	execSQL(t, w.pool, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'orderer', now(), now())`, orderer)
	p, err := store.Create(ctx, w.org, product.Draft{Name: "mugs", Manager: maker})
	require.NoError(t, err)
	make1, err := store.AddProcess(ctx, w.org, p.ID, product.ProcessDraft{Name: "Make", Owner: maker})
	require.NoError(t, err)
	_, err = store.Promote(ctx, w.org, p.ID, product.Promotion{Title: "Blue mugs", Summary: "Made to order"})
	require.NoError(t, err)
	_, err = store.Publish(ctx, w.org, p.ID, true)
	require.NoError(t, err)

	delivered, err := store.Place(ctx, p.ID, orderer, product.OrderDraft{Title: "A mug", Request: "Blue", For: product.ForMe}, orderer)
	require.NoError(t, err)
	_, err = store.Say(ctx, delivered.ID, product.Message{Author: maker, Side: product.Maker, Kind: product.KindMessage, Body: "Which blue?"})
	require.NoError(t, err)
	file, err := store.AddResult(ctx, delivered.ID, product.Upload{Name: "mug.png", MediaType: "image/png", Data: []byte("png")})
	require.NoError(t, err)
	board, err := store.Board(ctx, w.org, p.ID)
	require.NoError(t, err)
	require.Len(t, board.Items, 1)
	require.Equal(t, make1.ID, board.Items[0].Process)
	_, err = store.ChangeItem(ctx, w.org, board.Items[0].ID, "A mug", "A blue mug.")
	require.NoError(t, err)
	_, err = store.Finish(ctx, w.org, maker, board.Items[0].ID)
	require.NoError(t, err)
	open, err := store.Place(ctx, p.ID, orderer, product.OrderDraft{Title: "Another", For: product.ForMe}, orderer)
	require.NoError(t, err)
	own, err := store.Place(ctx, p.ID, maker, product.OrderDraft{Title: "Ours", For: product.ForOrganization}, w.org.String())
	require.NoError(t, err)
	botsOwn, err := store.Place(ctx, p.ID, maker, product.OrderDraft{Title: "Our bot's", For: product.ForBot},
		bot.BotGRN(w.org.Identifier, "reg-0123456789abcdef").String())
	require.NoError(t, err)
	kept, err := store.OrdersOfOthers(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, 2, kept)

	require.NoError(t, deleteOrg(ctx, w.orgs, w.org))

	for _, id := range []string{own.ID, botsOwn.ID} {
		_, err = store.Order(ctx, id)
		assert.ErrorIs(t, err, product.ErrOrderNotFound, "an order the maker placed with itself goes with it")
	}
	mine, err := store.Placed(ctx, orderer)
	require.NoError(t, err)
	assert.Len(t, mine, 2)
	o, err := store.Order(ctx, delivered.ID)
	require.NoError(t, err)
	assert.True(t, o.MakerDeleted)
	assert.Equal(t, w.org, o.Maker)
	assert.Empty(t, o.Product)
	assert.Equal(t, "mugs", o.ProductName)
	assert.Equal(t, "A blue mug.", o.Result)
	messages, err := store.Messages(ctx, o.ID)
	require.NoError(t, err)
	assert.Len(t, messages, 1)
	_, data, err := store.File(ctx, o.ID, file.ID)
	require.NoError(t, err)
	assert.Equal(t, []byte("png"), data)

	_, err = store.Say(ctx, o.ID, product.Message{Author: orderer, Side: product.Orderer, Kind: product.KindMessage, Body: "Hello?"})
	assert.ErrorIs(t, err, product.ErrMakerDeleted)
	_, err = store.AskChanges(ctx, o.ID, orderer, "Red")
	assert.ErrorIs(t, err, product.ErrMakerDeleted)
	waiting, err := store.Order(ctx, open.ID)
	require.NoError(t, err)
	assert.Equal(t, product.TurnNone, waiting.Turn, "nobody is left to answer it")
	withdrawn, err := store.Withdraw(ctx, open.ID)
	require.NoError(t, err)
	assert.Equal(t, product.OrderWithdrawn, withdrawn.State)

	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(w.org, "another by the same identifier")))
	received, err := store.Received(ctx, w.org, "")
	require.NoError(t, err)
	assert.Empty(t, received)
}

// published registers slug in acme, makes it public and has it reviewed.
func publishedApp(t *testing.T, s *apppg.Store, slug string) *app.App {
	t.Helper()
	a, err := app.NewApp(orgRootGRN("acme"), app.Registration{Slug: slug, Name: slug, Instances: app.InstancesOne}, grn.Actions())
	require.NoError(t, err)
	a, err = s.CreateApp(t.Context(), a)
	require.NoError(t, err)
	public := app.VisibilityPublic
	pending, err := s.ChangeApp(t.Context(), a.GRN, false, func(held *app.App) error {
		return held.Apply(app.Change{Visibility: &public}, grn.Actions())
	})
	require.NoError(t, err)
	approved, err := s.ChangeApp(t.Context(), a.GRN, false, func(held *app.App) error {
		return held.Approve(pending.Review.Number)
	})
	require.NoError(t, err)
	return approved
}

// TestOrgDeletion_WhoInstalledAnAppReadsWhyItIsGone takes one app of acme
// away in each of the three ways, and has globex, which installed them
// all, uninstall a fourth itself.
func TestOrgDeletion_WhoInstalledAnAppReadsWhyItIsGone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s, _ := registered(t, p, "reports")
	installed := map[string]*app.Installation{}
	for _, slug := range []string{"deleted-app", "unpublished-app", "left-app", "own-doing"} {
		installed[slug] = install(t, s, "globex", publishedApp(t, s, slug))
	}
	// globex runs a bot through one of them, and has told the cluster of a
	// second one to delete its own, which it did.
	place := instancesOf(t, p, installed["left-app"], 1)[0]
	placing := botpg.New(p, keySpace(t, p))
	for _, id := range []string{"mira", "noah"} {
		_, _, err := placing.Declare(ctx, place, id, object(t, id))
		require.NoError(t, err)
	}
	contacts(t, p, place, 0)
	_, err := placing.Tombstone(ctx, place, "noah")
	require.NoError(t, err)
	require.NoError(t, placing.KeepReport(ctx, place, running("apply", "mira")))
	install(t, s, "acme", must(s.GetApp(ctx, installed["deleted-app"].App))(t))
	lifecycle := app.Lifecycle{Store: s, Policies: &purgeRecorder{}}
	actor := grn.New("acme", "user", "ada")
	reach, err := orgsOn(p).DeletionReach(ctx, orgRootGRN("acme"))
	require.NoError(t, err)
	assert.Len(t, reach.Installed, 4, "the owner's own installation reaches nobody else")
	for _, i := range reach.Installed {
		assert.Equal(t, i.App == installed["left-app"].App, i.Bots == 1, i.Name)
	}

	_, err = lifecycle.Delete(ctx, actor, must(s.GetApp(ctx, installed["deleted-app"].App))(t))
	require.NoError(t, err)
	_, err = lifecycle.Unpublish(ctx, actor, installed["unpublished-app"].App)
	require.NoError(t, err)
	_, err = lifecycle.Uninstall(ctx, actor, installed["own-doing"])
	require.NoError(t, err)
	told := func(slug string) map[string]orgevent.Kind {
		events, err := orgeventpg.New(p, keySpace(t, p)).Events(ctx, orgRootGRN(slug), listfilter.Filter{Limit: 50})
		require.NoError(t, err)
		out := map[string]orgevent.Kind{}
		for _, e := range events {
			if e.Kind == orgevent.AppDeleted || e.Kind == orgevent.AppUnpublished || e.Kind == orgevent.AppOwnerDeleted {
				assert.Equal(t, orgRootGRN("acme"), e.Who)
				assert.Equal(t, "acme", e.WhoName)
				assert.Equal(t, e.Detail == "left-app", e.BotsLeft == 1, "%s left %d bots", e.Detail, e.BotsLeft)
				out[e.Detail] = e.Kind
			}
		}
		return out
	}
	assert.Empty(t, told("acme"), "the owner reads nothing of its own doing")
	_, err = lifecycle.EndOrg(ctx, actor, orgRootGRN("acme"))
	require.NoError(t, err)
	assert.Equal(t, orgevent.AppDeleted, told("globex")["left-app"], "its owner is not deleted yet")
	require.NoError(t, deleteOrg(ctx, orgsOn(p), orgRootGRN("acme")))

	assert.Equal(t, map[string]orgevent.Kind{
		"deleted-app": orgevent.AppDeleted, "unpublished-app": orgevent.AppUnpublished, "left-app": orgevent.AppOwnerDeleted,
	}, told("globex"), "and stays told once the owner is gone")
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		require.NoError(t, err)
		return v
	}
}

// contacts records that place's connector made a request ago.
func contacts(t *testing.T, p *pgxpool.Pool, place grn.GRN, ago time.Duration) {
	t.Helper()
	execSQL(t, p, `INSERT INTO instance_contacts (instance_grn, last_contact_at) VALUES ($1, now() - $2::interval)
		ON CONFLICT (instance_grn) DO UPDATE SET last_contact_at = EXCLUDED.last_contact_at`, place.String(), ago.String())
}

// running is a report of a place that runs the declarations ids.
func running(mode string, ids ...string) bot.Report {
	r := bot.Report{ObservedAt: time.Now(), Declarations: []bot.DeclarationOutcome{}, Objects: []bot.ReportedObject{},
		Connector: bot.ReportConnector{Version: "0.1.0", Mode: mode, Namespaces: []string{"team-a"}}}
	for _, id := range ids {
		r.Objects = append(r.Objects, bot.ReportedObject{APIVersion: "bot.garam.sh/v1alpha1", Kind: "Bot", Namespace: "team-a",
			Name: id, Owner: bot.OwnerGaram, DeclarationID: id, Generation: 1, Status: json.RawMessage(`{}`)})
	}
	return r
}

func leavesNothing(grn.GRN) bool { return false }

// TestOrgDeletion_WaitsForAClusterToReportItsBotsGone holds that what is
// declared is deleted through the connector first: a deletion goes on
// once the report that follows names none of it, and not on one from
// before, nor on one that left its objects out.
func TestOrgDeletion_WaitsForAClusterToReportItsBotsGone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.New(p, keySpace(t, p))
	at := declarationRecords(t, p, 2)
	place, never := at[0], at[1]
	for _, id := range []string{"mira", "noah"} {
		_, _, err := s.Declare(ctx, place, id, object(t, id))
		require.NoError(t, err)
	}
	_, _, err := s.Declare(ctx, never, "unborn", object(t, "unborn"))
	require.NoError(t, err)
	contacts(t, p, place, 0)
	require.NoError(t, s.KeepReport(ctx, place, running("apply", "mira", "noah")))
	places, err := s.PlacesRunning(ctx, orgRootGRN("acme"))
	require.NoError(t, err)
	require.Len(t, places, 1, "an instance whose connector never came runs nothing")
	assert.Equal(t, 2, places[0].Bots)
	assert.True(t, places[0].Declared)
	assert.True(t, places[0].Reachable)

	brief := bot.Removal{Store: s, Within: 100 * time.Millisecond, Every: 10 * time.Millisecond}
	// The first wait is the one that tells them, so it is given the time
	// a loaded machine takes to write it.
	telling := bot.Removal{Store: s, Within: 2 * time.Second, Every: brief.Every}
	assert.ErrorIs(t, telling.End(ctx, orgRootGRN("acme"), leavesNothing), bot.ErrPlacesBusy)
	changes := page(t, s, place, "c.2", 10).Changes
	require.Len(t, changes, 2, "each is told to be deleted once, however long it waited")
	for _, c := range changes {
		assert.Equal(t, bot.OpDelete, c.Op)
	}
	require.NoError(t, s.KeepReport(ctx, place, running("apply", "noah")))
	assert.ErrorIs(t, brief.End(ctx, orgRootGRN("acme"), leavesNothing), bot.ErrPlacesBusy)
	omitted := running("apply")
	omitted.ObjectsOmitted = 1
	require.NoError(t, s.KeepReport(ctx, place, omitted))
	assert.ErrorIs(t, brief.End(ctx, orgRootGRN("acme"), leavesNothing), bot.ErrPlacesBusy)

	// The connector reports while the deletion waits.
	patient := bot.Removal{Store: s, Within: 30 * time.Second, Every: 10 * time.Millisecond}
	ended := make(chan error, 1)
	go func() { ended <- patient.End(ctx, orgRootGRN("acme"), leavesNothing) }()
	require.NoError(t, s.KeepReport(ctx, place, running("apply")))
	assert.NoError(t, <-ended)
	places, err = s.PlacesRunning(ctx, orgRootGRN("acme"))
	require.NoError(t, err)
	assert.Empty(t, places)
}

// TestOrgDeletion_LeavesAClusterItCannotTellOnlyWhereThatWasShown holds
// each way a cluster cannot be told, and that a deletion goes on without
// it only where its owner was shown so.
func TestOrgDeletion_LeavesAClusterItCannotTellOnlyWhereThatWasShown(t *testing.T) {
	ctx := context.Background()
	for name, make := range map[string]func(t *testing.T, p *pgxpool.Pool, s *botpg.Store, place grn.GRN){
		"silent past its interval": func(t *testing.T, p *pgxpool.Pool, s *botpg.Store, place grn.GRN) {
			require.NoError(t, s.KeepReport(ctx, place, running("apply", "mira")))
			contacts(t, p, place, bot.DefaultContactInterval+bot.ContactGrace+time.Second)
		},
		"one that only reports": func(t *testing.T, p *pgxpool.Pool, s *botpg.Store, place grn.GRN) {
			contacts(t, p, place, 0)
			require.NoError(t, s.KeepReport(ctx, place, running("reportOnly", "mira")))
		},
		"one that has not deleted for minutes": func(t *testing.T, p *pgxpool.Pool, s *botpg.Store, place grn.GRN) {
			contacts(t, p, place, 0)
			_, err := s.Tombstone(ctx, place, "mira")
			require.NoError(t, err)
			require.NoError(t, s.KeepReport(ctx, place, running("apply", "mira")))
			execSQL(t, p, `UPDATE bot_declarations SET updated_at = now() - $1::interval WHERE id = 'mira'`,
				(bot.RemovalSlowAfter + time.Second).String())
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := pool(t)
			truncate(t, p)
			s := botpg.New(p, keySpace(t, p))
			place := declarationRecords(t, p, 1)[0]
			_, _, err := s.Declare(ctx, place, "mira", object(t, "mira"))
			require.NoError(t, err)
			make(t, p, s, place)
			removal := bot.Removal{Store: s, Within: 5 * time.Second, Every: 10 * time.Millisecond}

			assert.ErrorIs(t, removal.End(ctx, orgRootGRN("acme"), leavesNothing), bot.ErrPlaceSilent)
			shown := org.Confirm(org.Reach{}, []grn.GRN{place})
			assert.NoError(t, removal.End(ctx, orgRootGRN("acme"), shown.Leaves))
			_, err = s.GetDeclaration(ctx, place, "mira")
			assert.ErrorIs(t, err, bot.ErrDeclarationNotFound, "it is told too, should it come back in time")
		})
	}
}

// TestOrgDeletion_NobodyJoinsBetweenConfirmingAndDeleting holds rule 4:
// a deletion begins only of what was confirmed, and what would join is
// refused from there until it is done or lapses.
func TestOrgDeletion_NobodyJoinsBetweenConfirmingAndDeleting(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs, users := orgsOn(p), userpg.New(p)
	s, _ := registered(t, p, "reports")
	acme := orgRootGRN("acme")
	member := func(name string) *org.Membership {
		g := grn.New(grn.RootOwner, user.ServiceType, name)
		require.NoError(t, users.Create(ctx, user.New(g, name)))
		return org.NewMembership(acme, g, org.RoleOwner)
	}
	owner, second, third := member("owner"), member("second"), member("third")
	require.NoError(t, orgs.AddMember(ctx, owner))
	shown := func() org.Confirmation {
		reach, err := orgs.DeletionReach(ctx, acme)
		require.NoError(t, err)
		return org.Confirm(reach, nil)
	}

	alone := shown()
	require.NoError(t, orgs.AddMember(ctx, second))
	assert.ErrorIs(t, orgs.BeginDeletion(ctx, acme, alone), org.ErrOrgChanged, "a member joined after the preview")
	both := shown()
	a := publishedApp(t, s, "shared")
	elsewhere := install(t, s, "globex", a)
	assert.ErrorIs(t, orgs.BeginDeletion(ctx, acme, both), org.ErrOrgChanged, "an app of it was installed after the preview")
	require.NoError(t, orgs.BeginDeletion(ctx, acme, shown()))

	refused := func(do func() error) {
		t.Helper()
		assert.ErrorIs(t, do(), pgxerr.ErrOrgDeleting)
	}
	refused(func() error { return orgs.AddMember(ctx, third) })
	refused(func() error {
		_, err := connectionpg.New(p).Connect(ctx, connection.Record{Org: acme, Name: "late", Provider: "tracker",
			ConnectedBy: owner.User.String(), Status: connection.StatusConnected}, connection.Sealed{AccessToken: []byte("sealed")})
		return err
	})
	require.NoError(t, orgs.CreateInvitation(ctx, org.NewInvitation("late", acme, org.RoleMember, owner.User, time.Now().Add(time.Hour))))
	refused(func() error { _, err := orgs.AcceptInvitation(ctx, "late", third.User); return err })
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgRootGRN("initech"), "initech")))
	refused(func() error {
		i, err := app.NewInstallation(orgRootGRN("initech"), a, third.User, app.Scope{})
		require.NoError(t, err)
		_, err = s.CreateInstallation(ctx, i)
		return err
	})
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(orgRootGRN("globex"), third.User, org.RoleOwner)), "the control: another organization is joined")

	// It lapses, and then holds nothing back; whoever joined then is not
	// deleted by a request that began before.
	execSQL(t, p, `UPDATE org_deletions SET expires_at = now()`)
	require.NoError(t, orgs.AddMember(ctx, third))
	assert.ErrorIs(t, orgs.DeleteOrg(ctx, acme), org.ErrOrgChanged)
	require.NoError(t, orgs.BeginDeletion(ctx, acme, shown()))
	// Its app leaves the other organization first, under that one's own
	// lock, as the deletion has it.
	_, err := s.DeleteInstallation(ctx, elsewhere.GRN, app.EndedAppOwnerDeleted)
	require.NoError(t, err)
	require.NoError(t, finishDeletion(ctx, orgs, acme))
}

// deleteOrgSQL deletes the organizations whose GRN matches the LIKE
// pattern, each begun first, as a statement of a test that reads what
// the deletion of a row marks.
func deleteOrgSQL(pattern string) string {
	return `DO $$ DECLARE going text; BEGIN
		INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at)
		SELECT o.grn, '', ARRAY(SELECT m.user_grn FROM org_members m WHERE m.org_grn = o.grn), now() + interval '1 minute'
		FROM orgs o WHERE o.grn LIKE '` + pattern + `' ON CONFLICT DO NOTHING;
		FOR going IN SELECT grn FROM orgs WHERE grn LIKE '` + pattern + `' LOOP
			PERFORM set_config('garam.org_deletion', going, true);
			DELETE FROM orgs WHERE grn = going;
		END LOOP;
	END $$`
}

// deleteOrg deletes the organization as its owner does, begun with what
// it is now.
func deleteOrg(ctx context.Context, s *orgpg.Store, g grn.GRN) error {
	reach, err := s.DeletionReach(ctx, g)
	if err != nil {
		return err
	}
	if err := s.BeginDeletion(ctx, g, org.Confirm(reach, nil)); err != nil {
		return err
	}
	return finishDeletion(ctx, s, g)
}

// finishDeletion takes a begun deletion through the services to its end.
func finishDeletion(ctx context.Context, s *orgpg.Store, g grn.GRN) error {
	if err := askServices(ctx, s, g); err != nil {
		return err
	}
	return s.DeleteOrg(ctx, g)
}

// askServices takes a begun deletion to where only the organization itself is
// left of it.
func askServices(ctx context.Context, s *orgpg.Store, g grn.GRN) error {
	if err := s.BeginErasing(ctx, g, g); err != nil {
		return err
	}
	p, ok := poolOf.Load(s)
	if !ok {
		return errors.New("the store is not one orgsOn made")
	}
	_, err := erasuresOn(p.(*pgxpool.Pool)).Ask(ctx, orgservice.Subject{GRN: g, Org: true})
	return err
}

// TestOrgDeletion_IsOfAnOrganizationWhoseDeletionBegan holds that no
// statement deletes an organization whose deletion was not begun or
// lapsed, or that its transaction does not name, and that one begun goes.
func TestOrgDeletion_IsOfAnOrganizationWhoseDeletionBegan(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgsOn(p)
	acme := orgRootGRN("acme")
	createOrgs(t, p, "acme")
	straight := func() error {
		_, err := p.Exec(ctx, `DELETE FROM orgs WHERE grn = $1`, acme.String())
		return err
	}
	naming := func(named grn.GRN) error {
		return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('garam.org_deletion', $1, true)`, named.String()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM orgs WHERE grn = $1`, acme.String())
			return err
		})
	}
	left := func() int { return countRows(t, p, `SELECT count(*) FROM orgs WHERE grn = $1`, acme.String()) }

	assert.ErrorContains(t, straight(), "was not begun")
	assert.ErrorIs(t, orgs.DeleteOrg(ctx, acme), org.ErrOrgChanged)
	require.NoError(t, orgs.BeginDeletion(ctx, acme, org.Confirm(org.Reach{}, nil)))
	assert.ErrorContains(t, straight(), "was not begun", "a deletion that stands is not enough")
	assert.ErrorContains(t, naming(orgRootGRN("globex")), "was not begun", "nor is another one's")
	execSQL(t, p, `UPDATE org_deletions SET expires_at = now()`)
	assert.ErrorContains(t, naming(acme), "was not begun", "nor is one that lapsed")
	assert.ErrorIs(t, orgs.DeleteOrg(ctx, acme), org.ErrOrgChanged)
	assert.Equal(t, 1, left())

	require.NoError(t, deleteOrg(ctx, orgs, acme))
	assert.Zero(t, left())
}

// TestOrgDeletion_HoldsWhatIsInFlightBeforeItForgets holds the order of
// the triggers: the deletion is checked, then takes the locks a message
// in flight waits for, and only then deletes messages.
func TestOrgDeletion_HoldsWhatIsInFlightBeforeItForgets(t *testing.T) {
	rows, err := pool(t).Query(context.Background(), `SELECT tgname FROM pg_trigger
		WHERE tgrelid = 'orgs'::regclass AND NOT tgisinternal AND tgtype & 10 = 10 ORDER BY tgname COLLATE "C"`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{"orgs_begun", "orgs_hold_before_cascade", "orgs_keep_orders", "orgs_leave_no_task_errand", "orgs_leave_nothing"}, names)
}

// TestOrgDeletion_GoesOnWithWhatItRemovedAlready holds that a request
// sent again is taken with the confirmation it was sent with, though it
// uninstalled an app since.
func TestOrgDeletion_GoesOnWithWhatItRemovedAlready(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgsOn(p)
	s, _ := registered(t, p, "reports")
	installed := install(t, s, "globex", publishedApp(t, s, "shared"))
	reach, err := orgs.DeletionReach(ctx, orgRootGRN("acme"))
	require.NoError(t, err)
	shown, err := org.ParseConfirmation(org.Confirm(reach, nil).String())
	require.NoError(t, err)
	require.NoError(t, orgs.BeginDeletion(ctx, orgRootGRN("acme"), shown))
	_, err = s.DeleteInstallation(ctx, installed.GRN, app.EndedAppOwnerDeleted)
	require.NoError(t, err)

	assert.NoError(t, orgs.BeginDeletion(ctx, orgRootGRN("acme"), shown))
	execSQL(t, p, `UPDATE org_deletions SET expires_at = now()`)
	assert.ErrorIs(t, orgs.BeginDeletion(ctx, orgRootGRN("acme"), shown), org.ErrOrgChanged, "once lapsed it is read anew")
}

// TestOrgDeletion_DeclaresNothingOnceItBegan holds the same for what is
// declared on the organization's instances.
func TestOrgDeletion_DeclaresNothingOnceItBegan(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	s := botpg.New(p, keySpace(t, p))
	place := declarationRecords(t, p, 1)[0]
	_, _, err := s.Declare(ctx, place, "mira", object(t, "mira"))
	require.NoError(t, err)
	require.NoError(t, orgsOn(p).BeginDeletion(ctx, orgRootGRN("acme"), org.Confirm(org.Reach{}, nil)))

	_, _, err = s.Declare(ctx, place, "noah", object(t, "noah"))
	assert.ErrorIs(t, err, pgxerr.ErrOrgDeleting)
	_, _, err = s.Declare(ctx, place, "mira", object(t, "mira"))
	assert.ErrorIs(t, err, pgxerr.ErrOrgDeleting)
	assert.NoError(t, s.TombstoneAll(ctx, place))
}

// TestOrgDeletion_WhoJoinsAsItBeginsIsSeenOrRefused races joins with the
// beginning of a deletion: one that lands before is a change, and one
// after is refused, so none is a member the deletion did not read.
func TestOrgDeletion_WhoJoinsAsItBeginsIsSeenOrRefused(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs, users := orgsOn(p), userpg.New(p)
	for round := range 20 {
		o := orgRootGRN(fmt.Sprint("race-", round))
		require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(o, "race")))
		g := grn.New(grn.RootOwner, user.ServiceType, fmt.Sprint("racer-", round))
		require.NoError(t, users.Create(ctx, user.New(g, "racer")))
		start, joined, begun := make(chan struct{}), make(chan error, 1), make(chan error, 1)
		go func() { <-start; joined <- orgs.AddMember(ctx, org.NewMembership(o, g, org.RoleMember)) }()
		go func() { <-start; begun <- orgs.BeginDeletion(ctx, o, org.Confirm(org.Reach{}, nil)) }()
		close(start)
		if join, begin := <-joined, <-begun; join == nil {
			assert.ErrorIs(t, begin, org.ErrOrgChanged)
		} else {
			assert.ErrorIs(t, join, pgxerr.ErrOrgDeleting)
			assert.NoError(t, begin)
		}
	}
}

// TestOrgDeletion_TakesWhatNoForeignKeyDoesAndLeavesTheOthersRecords
// deletes acme beside globex: the messages of either side of acme and its
// errands go, and a send between the two stays on record for globex.
func TestOrgDeletion_TakesWhatNoForeignKeyDoesAndLeavesTheOthersRecords(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgsOn(p)
	acme, globex := orgRootGRN("acme"), orgRootGRN("globex")
	createOrgs(t, p, "acme", "globex")
	bots := map[string]string{"a": bot.BotGRN("acme", "a").String(), "g": bot.BotGRN("globex", "g").String()}
	owners := map[string]string{"a": acme.String(), "g": globex.String()}
	for _, way := range []string{"aa", "ag", "ga", "gg"} {
		from, to := way[:1], way[1:]
		execSQL(t, p, `INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, created_at)
			VALUES ($1, $2, $3, $1, 'hello', now())`, way, bots[to], bots[from])
		execSQL(t, p, `INSERT INTO audit_send_events (sender_grn, recipient_grn, sender_org, recipient_org, decision, recorded_at)
			VALUES ($1, $2, $3, $4, 'refused', now())`, bots[from], bots[to], owners[from], owners[to])
	}
	for _, o := range owners {
		execSQL(t, p, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name)
			VALUES ('grn:root/iam/user/ada', gen_random_uuid(), $1, gen_random_uuid(), 'grn:root/iam/bot/scout', 'Scout')`, o)
	}

	require.NoError(t, deleteOrg(ctx, orgs, acme))

	left := func(query string) []string {
		t.Helper()
		rows, err := p.Query(ctx, query, []string{acme.String(), globex.String()})
		require.NoError(t, err)
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		require.NoError(t, err)
		return out
	}
	assert.Equal(t, []string{"gg"}, left(`SELECT id FROM messages WHERE 'grn:root/iam/org/' || grn_org(sender_grn) = ANY ($1)`))
	assert.Equal(t, []string{globex.String()}, left(`SELECT org_grn FROM cowork_errands WHERE org_grn = ANY ($1)`))
	assert.Equal(t, []string{globex.String()}, left(`SELECT DISTINCT org_grn FROM cowork_errand_events WHERE org_grn = ANY ($1)`))
	sends, err := auditpg.NewEventStore(p).ListSends(ctx, globex, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	assert.Len(t, sends, 3, "each send globex took part in")
	assert.Equal(t, 3, countRows(t, p, `SELECT count(*) FROM audit_send_events`), "and none of acme alone")

	// The identifier names no reader of them, should it be taken again.
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(acme, "another by the same identifier")))
	sends, err = auditpg.NewEventStore(p).ListSends(ctx, acme, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, sends)
}

// TestOrgDeletion_IsNotUndoneOverAnOrderItKept holds that migration
// 000216 goes back only where it kept nobody's order.
func TestOrgDeletion_IsNotUndoneOverAnOrderItKept(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	// What leans on it goes back before it: the grants to garam's staff
	// and the waits and automations of bots.
	var files []string
	for _, later := range []string{"staff_grants", "bot_waits", "bot_automations"} {
		found, err := filepath.Glob(migrationsDir(t) + "/*_" + later + ".down.sql")
		require.NoError(t, err)
		require.Len(t, found, 1)
		files = append(files, found...)
	}
	var down []byte
	for _, file := range append(files, migrationsDir(t)+"/000216_org_deletion.down.sql") {
		statements, err := os.ReadFile(file)
		require.NoError(t, err)
		down = append(append(down, statements...), '\n')
	}
	undo := func() error {
		tx, err := p.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		_, err = tx.Exec(ctx, string(down))
		return err
	}
	require.NoError(t, undo())
	execSQL(t, p, `INSERT INTO store_orders (deleted_maker, product_name, placed_by_grn, for_kind, for_grn, title)
		VALUES ('gone', 'mugs', 'grn:root/iam/user/ada', 'me', 'grn:root/iam/user/ada', 'A mug')`)
	assert.ErrorContains(t, undo(), "orders of deleted organizations are kept")
}
