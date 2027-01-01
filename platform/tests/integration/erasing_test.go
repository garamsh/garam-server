package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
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

	err := accountpg.New(w.p).WithServices(erasures).Erase(t.Context(), w.ada)

	assert.ErrorIs(t, err, account.ErrServicesBusy)
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM users WHERE grn = $1`, w.ada.String()))
}
