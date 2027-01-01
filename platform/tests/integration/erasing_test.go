package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	documentdb "github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// declare runs what Cowork declared of sub, and nothing else: no cascade
// does its work, since the account and the organization stay.
func declare(t *testing.T, w erasingWorld, sub orgservice.Subject) {
	t.Helper()
	require.NoError(t, pgx.BeginFunc(t.Context(), w.p, func(tx pgx.Tx) error {
		return documentpg.New(w.p, nil, nil).EraseDeclared(t.Context(), tx, sub)
	}))
}

// TestErasing_CoworksDeclarationAloneLeavesNoColumnNamingThePerson holds
// that the statements Cowork declared are enough for a person: every
// column of Cowork's that is of the person alone holds them no more, and
// what is another's stays.
func TestErasing_CoworksDeclarationAloneLeavesNoColumnNamingThePerson(t *testing.T) {
	w := newErasingWorld(t)
	type held struct{ table, column string }
	var erased []held
	bobs := map[held]int{}
	for table, columns := range listedColumns(columnsErased) {
		if _, cowork := tableOwners[serviceDir][table]; !cowork {
			continue
		}
		for _, column := range columns {
			if !namesAPerson(column) {
				continue
			}
			h := held{table, column}
			w.seed(t, table, column, w.ada)
			w.seed(t, table, column, w.bob)
			erased = append(erased, h)
			bobs[h] = w.holding(t, table, column, w.bob)
		}
	}
	require.Greater(t, len(erased), 7)

	declare(t, w, orgservice.Subject{GRN: w.ada})

	for _, h := range erased {
		assert.Zero(t, w.holding(t, h.table, h.column, w.ada), "%s.%s", h.table, h.column)
		assert.Equal(t, bobs[h], w.holding(t, h.table, h.column, w.bob), "%s.%s", h.table, h.column)
	}
}

// TestErasing_CoworksDeclarationAloneLeavesNoRowOfTheOrganization holds
// that the statements Cowork declared are enough for an organization:
// no table of Cowork's that names one keeps a row of it.
func TestErasing_CoworksDeclarationAloneLeavesNoRowOfTheOrganization(t *testing.T) {
	w := newErasingWorld(t)
	var tables []string
	for table, columns := range columnsOf(t) {
		for _, c := range columns {
			// The list of objects to delete is what the declaration leaves.
			if _, cowork := tableOwners[serviceDir][table]; c.name == "org_grn" && cowork && table != "cowork_object_deletions" {
				tables = append(tables, table)
			}
		}
	}
	require.Greater(t, len(tables), 7)
	w = newErasingWorld(t)
	for _, table := range tables {
		w.seed(t, table, "org_grn", w.acme)
	}

	declare(t, w, orgservice.Subject{GRN: w.acme, Org: true})

	for _, table := range tables {
		assert.Zero(t, w.holding(t, table, "org_grn", w.acme), table)
	}
}

// slowCowork is Cowork that never says done by itself.
type slowCowork struct{ *documentpg.Store }

func (slowCowork) Erase(context.Context, orgservice.Subject) (bool, error) { return false, nil }

// erasing begins the deletion of the world's organization and its
// erasing.
func erasing(t *testing.T, w erasingWorld, store *orgpg.Store) {
	t.Helper()
	reach, err := store.DeletionReach(t.Context(), w.acme)
	require.NoError(t, err)
	require.NoError(t, store.BeginDeletion(t.Context(), w.acme, org.Confirm(reach, nil)))
	require.NoError(t, store.BeginErasing(t.Context(), w.acme, w.ina))
}

// longAgo puts the beginning of the erasing past the half hour.
func longAgo(t *testing.T, w erasingWorld) {
	t.Helper()
	execSQL(t, w.p, `UPDATE org_deletions SET erasing_at = now() - interval '31 minutes' WHERE org_grn = $1`, w.acme.String())
}

func slowErasures(p *pgxpool.Pool) *orgservicepg.Erasures {
	return orgservicepg.NewErasures(p, map[string]orgservice.Erasure{orgservice.Cowork: slowCowork{documentpg.New(p, nil, nil)}},
		func(string, grn.GRN, error) {})
}

// TestErasing_PastTheHalfHourCoworksDeclarationEndsAnOrganization runs the
// fallback inside the deletion with Cowork's own statements, and holds that
// of two processes at it one deletes and the other finds none.
func TestErasing_PastTheHalfHourCoworksDeclarationEndsAnOrganization(t *testing.T) {
	ctx := t.Context()
	w := newErasingWorld(t)
	store := orgpg.New(w.p).WithKeys(keysOn(w.p)).WithServices(slowErasures(w.p))
	w.seed(t, "cowork_nodes", "org_grn", w.acme)
	erasing(t, w, store)
	assert.ErrorIs(t, store.DeleteOrg(ctx, w.acme), orgservice.ErrStillErasing)
	longAgo(t, w)

	both := make(chan error, 2)
	for range 2 {
		go func() { both <- store.DeleteOrg(ctx, w.acme) }()
	}
	first, second := <-both, <-both
	if first != nil {
		first, second = second, first
	}

	require.NoError(t, first)
	assert.ErrorIs(t, second, org.ErrOrgNotFound)
	assert.ErrorIs(t, store.BeginErasing(ctx, w.acme, w.ina), org.ErrOrgNotFound)
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM cowork_nodes`))
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM service_erasures WHERE declared`))
}

// A release before this one sets the date of a deletion it is asked, also
// of one being erased. The erasing sets it again and goes on whoever joined.
func TestErasing_ADateAnOlderReleaseShortenedLeavesNothingClosedForGood(t *testing.T) {
	ctx := t.Context()
	w := newErasingWorld(t)
	store := orgpg.New(w.p).WithKeys(keysOn(w.p)).WithServices(slowErasures(w.p))
	erasing(t, w, store)
	longAgo(t, w)
	execSQL(t, w.p, `UPDATE org_deletions SET expires_at = now() - interval '1 minute'`)
	who := grnOf("user", "late")
	require.NoError(t, userpg.New(w.p).Create(ctx, user.New(who, "Late")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.acme, who, org.RoleMember)))

	require.NoError(t, store.BeginErasing(ctx, w.acme, w.ina))

	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM org_deletions WHERE expires_at > now() + interval '99 years'`))
	require.NoError(t, store.DeleteOrg(ctx, w.acme))
}

func TestErasing_PastTheHalfHourAnAccountIsErasedAndItsServicesNotAsked(t *testing.T) {
	w := newErasingWorld(t)
	w.seed(t, "cowork_shares", "recipient_grn", w.ada)
	w.ask(t, w.ada)
	var declared int
	erasures := orgservicepg.NewErasures(w.p, map[string]orgservice.Erasure{orgservice.Cowork: brokenService{&declared}},
		func(string, grn.GRN, error) { t.Error("a service was asked") })
	execSQL(t, w.p, `UPDATE users SET deletion_due_at = now() - interval '31 minutes' WHERE grn = $1`, w.ada.String())

	require.NoError(t, accountpg.New(w.p, keysOn(w.p)).WithServices(erasures).Erase(t.Context(), w.ada))

	assert.Equal(t, 1, declared)
	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, w.ada.String()))
}

// What is written for a person after a service said done goes with their
// account all the same.
func TestErasing_WhatIsWrittenForAPersonAfterDoneStillGoes(t *testing.T) {
	ctx := t.Context()
	w := newErasingWorld(t)
	erasures := erasuresOn(w.p)
	who := orgservice.Subject{GRN: w.ada}
	done, err := erasures.Ask(ctx, who)
	require.NoError(t, err)
	require.True(t, done)
	w.seed(t, "cowork_shares", "recipient_grn", w.ada)

	require.NoError(t, pgx.BeginFunc(ctx, w.p, func(tx pgx.Tx) error { return erasures.Finish(ctx, tx, who, time.Time{}) }))

	assert.Zero(t, w.holding(t, "cowork_shares", "recipient_grn", w.ada))
}

// An organization of more pages than one transaction takes in time loses
// them a transaction at a time: all in one try that has the time, and one
// transaction's worth where the time is nearly over.
func TestErasing_ManyPagesAreErasedATransactionAtATime(t *testing.T) {
	w := newErasingWorld(t)
	w.seed(t, "cowork_nodes", "org_grn", w.acme)
	require.NoError(t, pgx.BeginFunc(t.Context(), w.p, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO cowork_nodes
			SELECT (jsonb_populate_record(n, jsonb_build_object('id', gen_random_uuid(), 'parent_id', n.id))).*
			FROM cowork_nodes n, generate_series(1, 4500) WHERE n.org_grn = $1`, w.acme.String())
		return err
	}))
	left := func() int {
		return countRows(t, w.p, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1`, w.acme.String())
	}
	erase := func(within time.Duration) bool {
		ctx, cancel := context.WithTimeout(t.Context(), within)
		defer cancel()
		done, err := documentpg.New(w.p, nil, nil).Erase(ctx, orgservice.Subject{GRN: w.acme, Org: true})
		require.NoError(t, err)
		return done
	}

	assert.False(t, erase(9*time.Second), "its time is nearly over")
	assert.Equal(t, 2501, left(), "what one transaction erased stays erased, the deeper pages first")
	assert.True(t, erase(time.Minute))
	assert.Zero(t, left())
}

// The erasing of an organization takes the lock a move holds before it
// locks any page.
func TestErasing_ErasingWaitsForAMove(t *testing.T) {
	ctx := t.Context()
	w := newErasingWorld(t)
	tx, err := w.p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	require.NoError(t, documentdb.New(tx).LockMoves(ctx, w.acme.String()))

	done := make(chan error, 1)
	go func() {
		_, err := documentpg.New(w.p, nil, nil).Erase(ctx, orgservice.Subject{GRN: w.acme, Org: true})
		done <- err
	}()
	require.Eventually(t, func() bool {
		return countRows(t, w.p, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`) > 0
	}, 10*time.Second, 20*time.Millisecond, "it did not wait")
	assert.Empty(t, done)
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-done)
}

// TestMigration000282_GoesDownLeavingNoDeletionThatNeverLapses: the
// release before knows no erasing.
func TestMigration000282_GoesDownLeavingNoDeletionThatNeverLapses(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_000282")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(282))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:root/iam/org/acme', 'Acme', now(), now())`)
	execSQL(t, p, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at, erasing_at, erasing_by)
		VALUES ('grn:root/iam/org/acme', 'c', '{}', now() + interval '100 years', now(), 'grn:root/iam/user/ina')`)

	require.NoError(t, m.Migrate(281))

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM org_deletions WHERE expires_at < now() + interval '11 minutes'`))
}

// brokenService never says done, and notes that its declaration ran.
type brokenService struct{ declared *int }

func (brokenService) Erase(context.Context, orgservice.Subject) (bool, error) {
	return false, errors.New("broken")
}

func (s brokenService) EraseDeclared(context.Context, pgx.Tx, orgservice.Subject) error {
	*s.declared++
	return nil
}

// TestErasing_AServiceThatDoesNotAnswerHoldsNoDateBack holds that a try
// that fails is told of, that the erasing waits half an hour, and that
// the base then runs the service's declaration and records that it did.
func TestErasing_AServiceThatDoesNotAnswerHoldsNoDateBack(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	var declared, told int
	erasures := orgservicepg.NewErasures(p, map[string]orgservice.Erasure{orgservice.Cowork: brokenService{&declared}},
		func(string, grn.GRN, error) { told++ })
	who := orgservice.Subject{GRN: grnOf("user", "ada")}
	finish := func(date time.Time) error {
		return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error { return erasures.Finish(ctx, tx, who, date) })
	}

	done, err := erasures.Ask(ctx, who)
	require.NoError(t, err)
	assert.False(t, done)
	assert.Equal(t, 1, told)

	assert.ErrorIs(t, finish(time.Time{}), orgservice.ErrStillErasing, "asked a moment ago")
	assert.ErrorIs(t, finish(time.Now().Add(-orgservice.DeclaredAfter+time.Minute)), orgservice.ErrStillErasing, "within the half hour of the date")
	assert.Zero(t, declared)

	require.NoError(t, finish(time.Now().Add(-orgservice.DeclaredAfter-time.Minute)))
	assert.Equal(t, 1, declared)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM service_erasures WHERE done_at IS NOT NULL AND declared`))

	// An organization's half hour is from when it was first asked.
	who = orgservice.Subject{GRN: orgRootGRN("acme"), Org: true}
	_, err = erasures.Ask(ctx, who)
	require.NoError(t, err)
	assert.ErrorIs(t, finish(time.Time{}), orgservice.ErrStillErasing)
	execSQL(t, p, `UPDATE service_erasures SET asked_at = now() - interval '31 minutes' WHERE subject_grn = $1`, who.GRN.String())
	require.NoError(t, finish(time.Time{}))
	assert.Equal(t, 2, declared)
}

// TestErasing_AProgramThatKnowsNoSuchServiceErasesNothing holds that a
// program refuses where there are rows of a service it does not know.
func TestErasing_AProgramThatKnowsNoSuchServiceErasesNothing(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	execSQL(t, p, `INSERT INTO service_erasures (subject_grn, service) VALUES ('grn:root/iam/user/x', 'later')`)
	who := orgservice.Subject{GRN: grnOf("user", "ada")}

	_, err := erasuresOn(p).Ask(ctx, who)
	assert.ErrorContains(t, err, "does not know")
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error { return erasuresOn(p).Finish(ctx, tx, who, time.Time{}) })
	assert.ErrorContains(t, err, "does not know")
}

// TestInbox_ARowGoesAYearAfterItCameUnlessItsTaskStillAsks holds ADR-0467
// decision 12: a row a year old is deleted, but for a move's while its
// task has a question nobody answered or took back.
func TestInbox_ARowGoesAYearAfterItCameUnlessItsTaskStillAsks(t *testing.T) {
	ctx := context.Background()
	w := newMovedWorld(t)
	row := func(owner, task, age string) {
		t.Helper()
		// The row stands alone: no task is needed to ask what is open.
		require.NoError(t, pgx.BeginFunc(ctx, w.db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, task_id, of_type, of_id, at)
				VALUES ($1, $2, 'task', 'x', $3, 'move', gen_random_uuid(), now() - $4::interval)`,
				owner, w.acme.String(), task, age)
			return err
		}))
	}
	const asking, answered, taken = "00000000-0000-0000-0000-000000000001",
		"00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000003"
	require.NoError(t, pgx.BeginFunc(ctx, w.db, func(tx pgx.Tx) error {
		// The rows stand alone: no task is needed to ask what is open.
		_, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
		if err != nil {
			return err
		}
		for _, of := range []string{asking, answered, taken} {
			if _, err := tx.Exec(ctx, `INSERT INTO task_questions (id, org_grn, task_id, by_grn, said, key_version, withdrawn_at)
				VALUES ($2::uuid, $1, $2::uuid, 'x', `+sealedAtOne+`, 1, CASE WHEN $3 THEN now() END)`,
				w.acme.String(), of, of == taken); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO task_answers (question_id, org_grn, task_id, by_grn, said, key_version)
			VALUES ($2::uuid, $1, $2::uuid, 'x', `+sealedAtOne+`, 1)`, w.acme.String(), answered)
		if err != nil {
			return err
		}
		return nil
	}))
	row("young", answered, "364 days")
	row("asking", asking, "366 days")
	row("answered", answered, "366 days")
	row("taken", taken, "366 days")

	require.NoError(t, w.taker.Inbox.SweepRows(ctx))

	rows, err := w.db.Query(ctx, `SELECT owner_grn FROM inbox_rows ORDER BY owner_grn`)
	require.NoError(t, err)
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{"asking", "young"}, left)
}

// TestErasing_WhatServicesErasedOfTheNameBeforeIsForgotten holds that an
// erasing begins anew: a service that said done of an earlier organization
// of the name is asked again.
func TestErasing_WhatServicesErasedOfTheNameBeforeIsForgotten(t *testing.T) {
	ctx := t.Context()
	w := newErasingWorld(t)
	execSQL(t, w.p, `INSERT INTO service_erasures (subject_grn, service, done_at) VALUES ($1, 'cowork', now())`, w.acme.String())
	store := orgsOn(w.p)
	reach, err := store.DeletionReach(ctx, w.acme)
	require.NoError(t, err)
	require.NoError(t, store.BeginDeletion(ctx, w.acme, org.Confirm(reach, nil)))

	require.NoError(t, store.BeginErasing(ctx, w.acme, w.ina))

	assert.Zero(t, countRows(t, w.p, `SELECT count(*) FROM service_erasures WHERE subject_grn = $1`, w.acme.String()))
}

// TestErasing_AnAccountWaitsForAServiceUntilTheHalfHour holds that an
// account whose service has not said done is left for the next pass.
func TestErasing_AnAccountWaitsForAServiceUntilTheHalfHour(t *testing.T) {
	w := newErasingWorld(t)
	w.ask(t, w.ada)
	var declared int
	erasures := orgservicepg.NewErasures(w.p, map[string]orgservice.Erasure{orgservice.Cowork: brokenService{&declared}},
		func(string, grn.GRN, error) {})

	err := accountpg.New(w.p, keysOn(w.p)).WithServices(erasures).Erase(t.Context(), w.ada)

	assert.ErrorIs(t, err, account.ErrServicesBusy)
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, w.ada.String()))
}
