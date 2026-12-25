package account_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/account"
)

var (
	made  = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	saved = made.Add(30 * 24 * time.Hour)
)

// closed is how long ago the ledger was saved, and opening the day given on
// top.
const closed, opening = 5 * time.Hour, 24 * time.Hour

func ledgerOf(waiting []account.Waiting, organizations ...account.Organization) account.Ledger {
	return account.Ledger{Source: account.Source{Environment: "https://garam.example/api", Began: made},
		ID: uuid.New(), SavedAt: saved, Waiting: waiting, Organizations: organizations}
}

func restoredWith(accounts []string, organizations ...account.Organization) account.Restored {
	return account.Restored{Source: account.Source{Environment: "https://garam.example/api", Began: made},
		Now: saved.Add(closed), NewestAt: made, Accounts: accounts, Organizations: organizations}
}

// TestReadLedger_RefusesWhatIsNotWhole: an empty or a cut file would take
// every deletion back.
func TestReadLedger_RefusesWhatIsNotWhole(t *testing.T) {
	whole := ledgerOf([]account.Waiting{}, account.Organization{GRN: "acme"})
	whole.Events = []account.LedgerEvent{}
	encoded, err := json.Marshal(whole)
	require.NoError(t, err)
	_, err = account.ReadLedger(bytes.NewReader(encoded))
	require.NoError(t, err)
	for _, part := range []string{"id", "saved_at", "began", "waiting", "events", "organizations"} {
		var file map[string]any
		require.NoError(t, json.Unmarshal(encoded, &file))
		delete(file, part)
		cut, err := json.Marshal(file)
		require.NoError(t, err)
		_, err = account.ReadLedger(bytes.NewReader(cut))
		assert.Error(t, err, "without %s", part)
	}
	for _, file := range [][]byte{nil, encoded[:len(encoded)/2]} {
		_, err := account.ReadLedger(bytes.NewReader(file))
		assert.Error(t, err, string(file))
	}
}

// TestLedger_Plan_RefusesWhatIsNotItsBackup: each refusal beside the plan
// the same ledger makes of the database it is for.
func TestLedger_Plan_RefusesWhatIsNotItsBackup(t *testing.T) {
	l := ledgerOf(nil)
	_, err := l.Plan(restoredWith(nil), nil)
	require.NoError(t, err)

	for name, c := range map[string]struct {
		db   func(*account.Restored)
		want error
	}{
		"the database it was saved from": {func(db *account.Restored) { db.SavedFrom = []uuid.UUID{l.ID} }, account.ErrSavedHere},
		"one it was restored into":       {func(db *account.Restored) { db.Carried = []uuid.UUID{l.ID} }, account.ErrCarried},
		"another environment":            {func(db *account.Restored) { db.Environment = "https://staging.example/api" }, account.ErrOtherSource},
		"another database":               {func(db *account.Restored) { db.Began = made.Add(time.Microsecond) }, account.ErrOtherSource},
		"a database used since":          {func(db *account.Restored) { db.NewestAt = saved.Add(time.Second) }, account.ErrOlderLedger},
	} {
		db := restoredWith(nil)
		c.db(&db)
		_, err := l.Plan(db, nil)
		assert.ErrorIs(t, err, c.want, name)
	}
}

// TestLedger_Plan_GivesTheTimeItWasClosed: who had time left when the
// api stopped has no less after, though the date passed before the ledger
// was saved. Who was held up past the date for long is due, and so is one
// whose erasing had begun.
func TestLedger_Plan_GivesTheTimeItWasClosed(t *testing.T) {
	begun := saved.Add(-time.Hour)
	p, err := ledgerOf([]account.Waiting{
		{Account: "ada", DueAt: saved.Add(time.Hour)},
		{Account: "bob", DueAt: saved.Add(-opening - time.Minute)},
		{Account: "cho", DueAt: saved.Add(-time.Minute)},
		{Account: "eve", DueAt: saved.Add(-2 * time.Hour), StartedAt: &begun},
	}).Plan(restoredWith([]string{"ada", "bob", "cho", "eve"}), nil)

	require.NoError(t, err)
	assert.Equal(t, []account.Waiting{
		{Account: "ada", DueAt: saved.Add(closed + opening + time.Hour)},
		{Account: "cho", DueAt: saved.Add(closed + opening - time.Minute)},
	}, p.Wait)
	require.Len(t, p.Erase, 2)
	assert.Equal(t, "bob", p.Erase[0].Account)
	assert.Equal(t, "eve", p.Erase[1].Account)
}

// TestLedger_Plan_OfOrganizations: one that is not the ledger's, or only
// has the GRN of one that is, is deleted; one that is stays, and is given
// its owners where only an erased account owns it.
func TestLedger_Plan_OfOrganizations(t *testing.T) {
	of := func(grn string, at time.Time, owners ...string) account.Organization {
		return account.Organization{GRN: grn, CreatedAt: at, Owners: owners}
	}
	l := ledgerOf(nil, of("stays", made, "ina"), of("again", saved, "ina"), of("handed", made, "ina", "new"), of("joined", made, "new"))
	l.Events = []account.LedgerEvent{{Account: "sol", Change: account.EventDeleted, At: saved}}
	db := restoredWith([]string{"bob", "ina", "sol"},
		of("again", made, "sol"), of("gone", made, "ina"), of("handed", made, "sol"), of("joined", made, "sol"), of("stays", made, "ina", "sol"))

	p, err := l.Plan(db, nil)
	require.NoError(t, err)
	assert.Equal(t, []account.Organization{of("again", made, "sol"), of("gone", made, "ina")}, p.Delete)
	assert.Equal(t, []account.Organization{of("handed", made, "ina")}, p.HandOver, "ina is given it, and not one the backup does not know")
	assert.Equal(t, []account.Ownerless{{Organization: "joined", Why: "its owners since joined after the backup was made"}}, p.Ownerless)

	p, err = l.Plan(db, map[string][]string{"joined": {"ina"}})
	require.NoError(t, err)
	assert.Contains(t, p.HandOver, of("joined", made, "ina"))
	assert.Empty(t, p.Ownerless)

	for organization, owner := range map[string]string{"handed": "ina", "stays": "bob", "again": "ina", "nowhere": "ina", "joined": "sol"} {
		_, err = l.Plan(db, map[string][]string{organization: {owner}})
		assert.Error(t, err, "%s is not given to %s", organization, owner)
	}
}
