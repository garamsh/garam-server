package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	orgexportpg "github.com/garamsh/garam-server/platform/internal/orgexport/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// exportPace is a pace at which a test sees what a deployment sees in
// minutes.
var exportPace = orgexport.Pace{
	Look: 10 * time.Millisecond, Clear: 10 * time.Millisecond, Lease: 2 * time.Second,
	Patience: 5 * time.Second, Again: 5 * time.Millisecond, Slowest: 20 * time.Millisecond, GiveUp: time.Hour,
}

// exportRoom is room for what a test makes.
var exportRoom = orgexport.Room{
	File: 1 << 30, Together: 1 << 40, Kept: func(context.Context, grn.GRN) (int64, error) { return 0, nil },
}

// exportWorld is an organization whose owner asks for its data.
type exportWorld struct {
	registrationWorld
	rows *orgexportpg.Store
}

func newExportWorld(t *testing.T, name string) exportWorld {
	t.Helper()
	return exportWorldOf(t, newRegistrationWorld(t, name))
}

func exportWorldOf(t *testing.T, r registrationWorld) exportWorld {
	t.Helper()
	w := exportWorld{registrationWorld: r}
	w.setRole(t, w.owner, org.RoleOwner)
	w.rows = orgexportpg.New(w.pool, keySpace(t, w.pool).Scoped(seal.Exports))
	return w
}

func (w exportWorld) setRole(t *testing.T, who grn.GRN, role org.Role) {
	t.Helper()
	w.run(t, `UPDATE org_members SET role = $3 WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), who.String(), string(role))
}

func (w exportWorld) run(t *testing.T, statement string, args ...any) {
	t.Helper()
	_, err := w.pool.Exec(context.Background(), statement, args...)
	require.NoError(t, err)
}

func (w exportWorld) prepare(t *testing.T) orgexport.Export {
	t.Helper()
	e, err := w.ask(w.owner)
	require.NoError(t, err)
	return e
}

// ask has who ask for a file, in a deployment with room for it.
func (w exportWorld) ask(who grn.GRN) (orgexport.Export, error) {
	return w.rows.Prepare(context.Background(), w.org, who, 0, 1<<40)
}

// state reads the export id as an owner's list has it.
func (w exportWorld) state(t *testing.T, id string) orgexport.Export {
	t.Helper()
	list, err := w.rows.List(context.Background(), w.org, listfilter.Filter{})
	require.NoError(t, err)
	for _, e := range list {
		if e.ID == id {
			return e
		}
	}
	require.Fail(t, "the organization has no such export", id)
	return orgexport.Export{}
}

// serve runs the service until the test ends or what it answers is
// called.
func (w exportWorld) serve(t *testing.T, store blob.Store, parts ...orgexport.Part) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		orgexport.NewService(w.rows, store, parts, exportRoom, exportPace).Run(ctx)
	}()
	stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

func (w exportWorld) becomes(t *testing.T, id string, state orgexport.State) orgexport.Export {
	t.Helper()
	require.Eventually(t, func() bool { return w.state(t, id).State == state }, 10*time.Second, 5*time.Millisecond, "the export is %s", state)
	return w.state(t, id)
}

// unpack reads the file id from store as a download does.
func (w exportWorld) unpack(t *testing.T, store blob.Store, id string) map[string]string {
	t.Helper()
	ctx := context.Background()
	f, err := w.rows.File(ctx, w.org, id)
	require.NoError(t, err)
	var whole []byte
	for i, object := range f.Objects {
		sealed, err := store.Get(ctx, object)
		require.NoError(t, err)
		plain, err := f.Piece(i).Open(f.Key, sealed)
		require.NoError(t, err)
		whole = append(whole, plain...)
	}
	assert.Equal(t, f.Size, int64(len(whole)))
	z, err := zip.NewReader(bytes.NewReader(whole), int64(len(whole)))
	require.NoError(t, err)
	out := map[string]string{}
	for _, entry := range z.File {
		r, err := entry.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		out[entry.Name] = string(data)
	}
	return out
}

func objectsIn(t *testing.T, store blob.Store) []string {
	t.Helper()
	var out []string
	for o, err := range store.List(context.Background()) {
		require.NoError(t, err)
		out = append(out, o.Name)
	}
	return out
}

// partFunc is a Part that a test writes.
type partFunc func(ctx context.Context, org grn.GRN, w orgexport.Writer) error

func (f partFunc) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	return f(ctx, org, w)
}

func TestOrgExport_HoldsTheOrganizationAndNoOther(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportorg"), memory.New()
	other, stranger := grnOf("org", "exportother"), grnOf("user", "exportother-owner")
	require.NoError(t, w.users.Create(ctx, user.New(stranger, "Mallory")))
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "Elsewhere")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, stranger, org.RoleOwner)))
	for i, of := range []grn.GRN{w.org, other} {
		name := []string{"Harbour", "Quarry"}[i]
		team, project := of.String()+"-team", of.String()+"-project"
		w.run(t, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, $3, now(), now())`, team, of.String(), name+" team")
		w.run(t, `INSERT INTO projects (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, $3, now(), now())`, project, of.String(), name+" project")
	}
	w.run(t, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, w.org.String()+"-team", w.sender.String())
	w.run(t, `INSERT INTO group_grants (group_grn, resource_grn, role, granted_by, granted_at) VALUES ($1, $2, 'member', $3, now())`,
		w.org.String()+"-team", w.org.String(), w.owner.String())

	e := w.prepare(t)
	w.serve(t, store, w.orgs)
	ready := w.becomes(t, e.ID, orgexport.Ready)
	assert.Positive(t, ready.Size)
	goes, ok := ready.GoesAt()
	require.True(t, ok)
	assert.WithinDuration(t, time.Now().Add(72*time.Hour), goes, time.Minute)

	files := w.unpack(t, store, e.ID)
	var members []struct{ ID, Name, Role string }
	require.NoError(t, json.Unmarshal([]byte(files["organization/members.json"]), &members))
	assert.ElementsMatch(t, []struct{ ID, Name, Role string }{
		{w.owner.String(), "Ada", "owner"}, {w.sender.String(), "Bob", "member"},
	}, members)
	var teams []struct {
		Name    string
		Members []struct{ ID string }
		Grants  []struct{ On, Role string }
	}
	require.NoError(t, json.Unmarshal([]byte(files["organization/teams.json"]), &teams))
	require.Len(t, teams, 1)
	assert.Equal(t, "Harbour team", teams[0].Name)
	assert.Equal(t, w.sender.String(), teams[0].Members[0].ID)
	assert.Equal(t, w.org.String(), teams[0].Grants[0].On)
	assert.Contains(t, files["organization/projects.json"], "Harbour project")
	assert.Contains(t, files["organization/organization.json"], `"name": "exportorg"`)

	for name, text := range files {
		for _, foreign := range []string{"Quarry", "Mallory", "Elsewhere"} {
			assert.NotContains(t, text, foreign, name)
		}
	}
	for _, object := range objectsIn(t, store) {
		sealed, err := store.Get(ctx, object)
		require.NoError(t, err)
		for _, plain := range []string{"organization/members.json", "Harbour", "PK\x03\x04"} {
			assert.False(t, bytes.Contains(sealed, []byte(plain)), "no plaintext is in the store: %s", plain)
		}
	}
}

func TestOrgExport_OneIsPreparedAtATimeAndByAnOwnerAlone(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportone")
	_, err := w.ask(w.sender)
	require.ErrorIs(t, err, orgexport.ErrNotOwner)
	w.setRole(t, w.sender, org.RoleOwner)
	w.run(t, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.sender.String())
	_, err = w.ask(w.sender)
	require.ErrorIs(t, err, orgexport.ErrNotOwner, "a suspended owner")
	w.run(t, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, w.sender.String())

	first := w.prepare(t)
	_, err = w.ask(w.sender)
	require.ErrorIs(t, err, orgexport.ErrPreparing)
	require.NoError(t, w.rows.Cancel(ctx, w.org, first.ID))
	_, err = w.ask(w.sender)
	require.NoError(t, err)
	assert.NoError(t, w.rows.Cancel(ctx, w.org, first.ID), "canceling again does nothing")
	assert.ErrorIs(t, w.rows.Delete(ctx, w.org, first.ID), orgexport.ErrState, "what was canceled is not deleted")
	assert.ErrorIs(t, w.rows.Delete(ctx, grnOf("org", "another"), first.ID), orgexport.ErrNotFound)
}

func TestOrgExport_ANewFileTakesThePlaceOfTheOneBefore(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportnew"), memory.New()
	w.serve(t, store, w.orgs)
	first := w.prepare(t)
	w.becomes(t, first.ID, orgexport.Ready)
	before := objectsIn(t, store)
	second := w.prepare(t)
	w.becomes(t, second.ID, orgexport.Ready)
	assert.Equal(t, orgexport.Deleted, w.state(t, first.ID).State)
	_, err := w.rows.File(ctx, w.org, first.ID)
	require.ErrorIs(t, err, orgexport.ErrState)
	w.unpack(t, store, second.ID)
	require.Eventually(t, func() bool { return len(objectsIn(t, store)) == 1 }, 10*time.Second, 5*time.Millisecond)
	assert.NotContains(t, objectsIn(t, store), before[0], "the objects go at once")

	assert.ErrorIs(t, w.rows.Cancel(ctx, w.org, second.ID), orgexport.ErrState, "what is ready is not canceled")
	require.NoError(t, w.rows.Delete(ctx, w.org, second.ID))
	assert.NoError(t, w.rows.Delete(ctx, w.org, second.ID), "deleting again does nothing")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE file_key IS NOT NULL`))
	require.Eventually(t, func() bool { return len(objectsIn(t, store)) == 0 }, 10*time.Second, 5*time.Millisecond)
	assert.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM org_export_object_deletions`) == 0
	}, 10*time.Second, 5*time.Millisecond)
}

func TestOrgExport_GoesWhereWhoAskedIsNoOwnerAnyMore(t *testing.T) {
	ctx := context.Background()
	for name, leaves := range map[string]string{
		"demoted":   `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn = $2`,
		"suspended": `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
		"removed":   `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`,
		"erased":    `DELETE FROM users WHERE grn = $2 AND $1 <> ''`,
	} {
		t.Run(name, func(t *testing.T) {
			w, store := newExportWorld(t, "exportleft"), memory.New()
			stop := w.serve(t, store, w.orgs)
			ready := w.prepare(t)
			w.becomes(t, ready.ID, orgexport.Ready)
			stop()
			preparing := w.prepare(t)

			w.run(t, `UPDATE org_members SET created_at = created_at WHERE org_grn = $1`, w.org.String())
			w.run(t, `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.sender.String())
			require.Equal(t, orgexport.Ready, w.state(t, ready.ID).State, "another's leaving and a change that leaves them an owner end nothing")
			require.Equal(t, orgexport.Preparing, w.state(t, preparing.ID).State)

			w.run(t, leaves, w.org.String(), w.owner.String())
			assert.Equal(t, orgexport.Deleted, w.state(t, ready.ID).State)
			assert.Equal(t, orgexport.Canceled, w.state(t, preparing.ID).State)
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE file_key IS NOT NULL`))
			due, err := w.rows.DueObjects(ctx, "", 10)
			require.NoError(t, err)
			assert.ElementsMatch(t, objectsIn(t, store), due, "its objects are due at once")
		})
	}
}

func TestOrgExport_AnOrganizationTakesItsFilesWithIt(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportgone"), memory.New()
	w.serve(t, store, w.orgs)
	w.becomes(t, w.prepare(t).ID, orgexport.Ready)
	require.Len(t, objectsIn(t, store), 1)
	w.run(t, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at) VALUES ($1, 'x', '{}', now() + interval '1 hour')`, w.org.String())
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT set_config('garam.org_deletion', $1, true)`, w.org.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `DELETE FROM orgs WHERE grn = $1`, w.org.String())
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_exports`))
	assert.Eventually(t, func() bool { return len(objectsIn(t, store)) == 0 }, 10*time.Second, 5*time.Millisecond)
}

func TestOrgExport_IsLeftWhereItIsCanceledMeanwhile(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportcancel"), memory.New()
	e, reached := w.prepare(t), make(chan struct{})
	var ended error
	answered := make(chan struct{})
	w.serve(t, store, partFunc(func(ctx context.Context, _ grn.GRN, to orgexport.Writer) error {
		defer close(answered)
		out, err := to.Create("organization/large", true)
		if err != nil {
			return err
		}
		// One piece is stored, and one waits in memory.
		if _, err := out.Write(make([]byte, blob.UnsizedPieceSize+1)); err != nil {
			return err
		}
		reached <- struct{}{}
		<-reached
		ended = to.Read(ctx, func(context.Context) error { return nil })
		return ended
	}))
	<-reached
	require.Len(t, objectsIn(t, store), 1)
	require.NoError(t, w.rows.Cancel(ctx, w.org, e.ID))
	reached <- struct{}{}
	<-answered
	assert.ErrorIs(t, ended, orgexport.ErrEnded, "the next batch reads nothing")
	assert.Equal(t, orgexport.Canceled, w.state(t, e.ID).State)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE file_key IS NOT NULL OR holder IS NOT NULL`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_export_object_deletions`),
		"the piece on its way is due once it cannot be")
}

func TestOrgExport_BeginsAnewWhereAProcessStoppedAndFailsAfterThree(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportstop")
	e := w.prepare(t)
	keys := map[blob.UnsizedKey]bool{}
	for number := 1; number <= orgexport.MaxFailures; number++ {
		try, ok, err := w.rows.Take(ctx, time.Minute)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, number, try.Number)
		keys[try.Key] = true
		_, err = w.rows.NamePiece(ctx, try, 0, 0)
		require.NoError(t, err)
		_, ok, err = w.rows.Take(ctx, time.Minute)
		require.NoError(t, err)
		require.False(t, ok, "it is held")
		w.run(t, `UPDATE org_exports SET held_until = clock_timestamp()`)
		assert.Equal(t, number-1, countRows(t, w.pool, `SELECT count(*) FROM org_export_object_deletions`), "the pieces of the try before are due")
	}
	assert.Len(t, keys, orgexport.MaxFailures, "each try has a key of its own")
	_, ok, err := w.rows.Take(ctx, time.Minute)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, orgexport.Failed, w.state(t, e.ID).State)
	assert.Equal(t, orgexport.MaxFailures, countRows(t, w.pool, `SELECT count(*) FROM org_export_object_deletions`))
}

func TestOrgExport_AnotherHasItWhereTheLeaseEnded(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportlease")
	w.prepare(t)
	first, _, err := w.rows.Take(ctx, time.Minute)
	require.NoError(t, err)
	require.NoError(t, w.rows.Renew(ctx, first, 0))
	second, ok, err := w.rows.Take(ctx, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	for name, err := range map[string]error{
		"renews": w.rows.Renew(ctx, first, time.Minute), "reads on": w.rows.Held(ctx, first),
		"finishes":  w.rows.Finish(ctx, first, 1, 0, 0, nil),
		"gives up":  w.rows.GiveBack(ctx, first, true),
		"abandons":  w.rows.Abandon(ctx, first),
		"stores on": func() error { _, err := w.rows.NamePiece(ctx, first, 0, 0); return err }(),
	} {
		assert.ErrorIs(t, err, orgexport.ErrEnded, name)
	}
	require.NoError(t, w.rows.Held(ctx, second))
	require.Error(t, w.rows.Finish(ctx, second, 1, 1, 0, nil), "a file cut short is never ready")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE state = 'preparing'`))
}

func TestOrgExport_AServerToldToStopGivesItBackUncounted(t *testing.T) {
	w, store := newExportWorld(t, "exporttold"), memory.New()
	e := w.prepare(t)
	for range orgexport.MaxFailures + 1 {
		reached := make(chan struct{})
		stop := w.serve(t, store, partFunc(func(ctx context.Context, _ grn.GRN, _ orgexport.Writer) error {
			close(reached)
			<-ctx.Done()
			return ctx.Err()
		}))
		<-reached
		stop()
		require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE state = 'preparing' AND holder IS NULL AND failures = 0`))
	}
	w.serve(t, store, w.orgs)
	w.becomes(t, e.ID, orgexport.Ready)
}

func TestOrgExport_FailsAfterThreeTriesThatFailed(t *testing.T) {
	w, store := newExportWorld(t, "exportfail"), memory.New()
	e := w.prepare(t)
	var tries atomic.Int32
	w.serve(t, store, partFunc(func(context.Context, grn.GRN, orgexport.Writer) error {
		tries.Add(1)
		return errorx.New(errorx.KindInternal, "it breaks")
	}))
	failed := w.becomes(t, e.ID, orgexport.Failed)
	assert.EqualValues(t, orgexport.MaxFailures, tries.Load())
	require.NotNil(t, failed.EndedAt)
	assert.Nil(t, failed.ReadyAt)
}

// awayStore refuses its first calls as a store that does not answer.
type awayStore struct {
	blob.Store
	refuse atomic.Int32
}

func (s *awayStore) Put(ctx context.Context, name string, data []byte) error {
	if s.refuse.Add(-1) >= 0 {
		return errorx.New(errorx.KindUnavailable, "the store is away")
	}
	return s.Store.Put(ctx, name, data)
}

func TestOrgExport_WaitsForWhatIsAwayAndLeavesNothingOut(t *testing.T) {
	w := newExportWorld(t, "exportaway")
	store := &awayStore{Store: memory.New()}
	store.refuse.Store(5)
	var away atomic.Int32
	away.Store(5)
	e := w.prepare(t)
	w.serve(t, store, partFunc(func(ctx context.Context, _ grn.GRN, to orgexport.Writer) error {
		out, err := to.Create("organization/said", false)
		if err != nil {
			return err
		}
		var said string
		err = to.Read(ctx, func(context.Context) error {
			if away.Add(-1) >= 0 {
				return errorx.New(errorx.KindUnavailable, "the key service is away")
			}
			said = "opened"
			return nil
		})
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, said)
		return err
	}))
	ready := w.becomes(t, e.ID, orgexport.Ready)
	assert.Zero(t, ready.Passed)
	assert.Equal(t, "opened", w.unpack(t, store, e.ID)["organization/said"])
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT try FROM org_exports`), "it is one try")
}

func TestOrgExport_NamesTheFirstThousandOfWhatDidNotOpen(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportpass"), memory.New()
	e := w.prepare(t)
	w.serve(t, store, partFunc(func(_ context.Context, _ grn.GRN, to orgexport.Writer) error {
		for i := range orgexport.MaxPassed + 5 {
			to.Pass(orgexport.Item{Kind: "page", ID: string(rune('a'+i%26)) + time.Duration(i).String()})
		}
		return nil
	}))
	ready := w.becomes(t, e.ID, orgexport.Ready)
	assert.Equal(t, orgexport.MaxPassed+5, ready.Passed)
	named, err := w.rows.Passed(ctx, w.org, e.ID, listfilter.Filter{})
	require.NoError(t, err)
	assert.Len(t, named, orgexport.MaxPassed)
	files := w.unpack(t, store, e.ID)
	var m struct {
		LeftOut      int
		LeftOutItems []orgexport.Item
	}
	require.NoError(t, json.Unmarshal([]byte(files["manifest.json"]), &m))
	assert.Equal(t, orgexport.MaxPassed+5, m.LeftOut)
	assert.ElementsMatch(t, named, m.LeftOutItems)
	assert.Contains(t, files["README.txt"], "1005 items could not be included")

	require.NoError(t, w.rows.Delete(ctx, w.org, e.ID))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_export_passed`), "they go with the file")
}

func TestOrgExport_TakesTheSmallestAndBeforeItOneThatWaitedAnHour(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportorder")
	weights := map[string]int64{"exportorder-large": 9000, "exportorder-small": 10, "exportorder-old": 8000}
	for name, weight := range weights {
		of := grnOf("org", name)
		require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(of, name)))
		require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(of, w.owner, org.RoleOwner)))
		_, err := w.rows.Prepare(ctx, of, w.owner, weight, 1<<40)
		require.NoError(t, err)
	}
	w.run(t, `UPDATE org_exports SET asked_at = asked_at - interval '61 minutes' WHERE weight = 8000`)
	var order []string
	for {
		try, ok, err := w.rows.Take(ctx, time.Minute)
		require.NoError(t, err)
		if !ok {
			break
		}
		order = append(order, try.Org.Identifier)
	}
	assert.Equal(t, []string{"exportorder-old", "exportorder-small", "exportorder-large"}, order)
}

func TestOrgExport_IsKeptThreeDays(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportkeep"), memory.New()
	stop := w.serve(t, store, w.orgs)
	e := w.prepare(t)
	w.becomes(t, e.ID, orgexport.Ready)
	stop()
	w.run(t, `UPDATE org_exports SET ready_at = clock_timestamp() - interval '71 hours 59 minutes'`)
	waiting := w.prepare(t)
	w.run(t, `UPDATE org_exports SET asked_at = clock_timestamp() - interval '59 minutes' WHERE id = $1`, waiting.ID)
	require.NoError(t, w.rows.Lapse(ctx, orgexport.Keep, time.Hour))
	require.Equal(t, orgexport.Ready, w.state(t, e.ID).State)
	require.Equal(t, orgexport.Preparing, w.state(t, waiting.ID).State)

	w.run(t, `UPDATE org_exports SET ready_at = clock_timestamp() - interval '72 hours' WHERE id = $1`, e.ID)
	w.run(t, `UPDATE org_exports SET asked_at = clock_timestamp() - interval '61 minutes' WHERE id = $1`, waiting.ID)
	require.NoError(t, w.rows.Lapse(ctx, orgexport.Keep, time.Hour))
	assert.Equal(t, orgexport.Deleted, w.state(t, e.ID).State)
	assert.Equal(t, orgexport.Failed, w.state(t, waiting.ID).State, "one nobody makes fails in the end")
}

func TestOrgExport_ARotationKeepsItsKey(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportrotate"), memory.New()
	stop := w.serve(t, store, w.orgs)
	e := w.prepare(t)
	w.becomes(t, e.ID, orgexport.Ready)
	stop()
	passes := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	keys, err := passes.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := passes.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, passes.Seal(ctx))
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE key_version = 2`), "it is sealed under the new key")
	assert.Contains(t, w.unpack(t, store, e.ID), "organization/members.json")
}

// TestOrgExport_AnOwnerLeavesAsAFileBecomesReady has one end what the
// other makes ready, with a file there already, and neither is refused
// for the other.
func TestOrgExport_AnOwnerLeavesAsAFileBecomesReady(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportleaves")
	made := func(try orgexport.Try) error { return w.rows.Finish(ctx, try, 0, 0, 0, nil) }
	for range 40 {
		w.run(t, `DELETE FROM org_exports`)
		w.setRole(t, w.owner, org.RoleOwner)
		w.prepare(t)
		first, _, err := w.rows.Take(ctx, time.Minute)
		require.NoError(t, err)
		require.NoError(t, made(first))
		w.prepare(t)
		second, _, err := w.rows.Take(ctx, time.Minute)
		require.NoError(t, err)
		finished := make(chan error, 1)
		go func() { finished <- made(second) }()
		w.setRole(t, w.owner, org.RoleAdmin)
		if err := <-finished; err != nil {
			require.ErrorIs(t, err, orgexport.ErrEnded)
		}
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_exports WHERE ended_at IS NULL`), "nothing of one who left stays")
	}
}

// TestOrgExport_ACancelLeavesNoPieceBehind ends exports while pieces are
// being named, and finds each object in one place alone.
func TestOrgExport_ACancelLeavesNoPieceBehind(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportrace")
	named := 0
	for range 30 {
		w.run(t, `UPDATE org_exports SET asked_at = asked_at - interval '1 day'`)
		e := w.prepare(t)
		try, ok, err := w.rows.Take(ctx, time.Minute)
		require.NoError(t, err)
		require.True(t, ok)
		canceled := make(chan error, 1)
		go func() { canceled <- w.rows.Cancel(ctx, w.org, e.ID) }()
		for number := 0; ; number++ {
			if _, err := w.rows.NamePiece(ctx, try, number, 0); err != nil {
				require.ErrorIs(t, err, orgexport.ErrEnded)
				break
			}
			named++
		}
		require.NoError(t, <-canceled)
	}
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_export_pieces`))
	assert.Equal(t, named, countRows(t, w.pool, `SELECT count(*) FROM org_export_object_deletions`))
}
