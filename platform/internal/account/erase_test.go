package account_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam/lib/grn"
)

// eraser erases every account it holds but those fails names.
type eraser struct {
	due   []grn.GRN
	fails map[grn.GRN]error
	tried []grn.GRN
}

func (e *eraser) Due(context.Context) ([]grn.GRN, error) { return e.due, nil }

func (e *eraser) Erase(_ context.Context, who grn.GRN) error {
	e.tried = append(e.tried, who)
	return e.fails[who]
}

// TestErasing_GoesOnPastWhatIsStuck: one account that cannot be erased
// keeps no other from it, is counted at each look, and one held back by
// an organization is tried again an hour later.
func TestErasing_GoesOnPastWhatIsStuck(t *testing.T) {
	ada, bob, eve := grn.New("root", "user", "ada"), grn.New("root", "user", "bob"), grn.New("root", "user", "eve")
	accounts := &eraser{due: []grn.GRN{ada, bob, eve}, fails: map[grn.GRN]error{
		ada: &account.LastOwnerError{Organizations: []account.Owned{{GRN: grn.Org("acme")}}},
		bob: errors.New("the database is away"),
	}}
	now, stuck := time.Now(), 0
	var failed []grn.GRN
	erasing := account.NewErasing(accounts, func(n int) { stuck = n },
		func(who grn.GRN, _ error) { failed = append(failed, who) }, func() time.Time { return now })
	look := func(tried ...grn.GRN) {
		t.Helper()
		accounts.tried = nil
		erasing.Look(t.Context())
		assert.Equal(t, tried, accounts.tried)
		assert.Equal(t, 2, stuck)
	}

	look(ada, bob, eve)
	assert.Equal(t, []grn.GRN{ada, bob}, failed)
	accounts.due = []grn.GRN{ada, bob}
	now = now.Add(time.Minute)
	look(bob)
	now = now.Add(account.LookedAgainAfter)
	look(ada, bob)

	accounts.fails = nil
	now = now.Add(account.LookedAgainAfter)
	erasing.Look(t.Context())
	assert.Zero(t, stuck)
}
