package account_test

import (
	"context"
	"errors"
	"slices"
	"strings"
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
	// uncounted is what counting them answers.
	uncounted error
}

func (e *eraser) Due(context.Context) ([]grn.GRN, error) { return e.due, nil }

func (e *eraser) Overdue(_ context.Context, past time.Duration) (int, error) {
	if past != account.StuckAfter {
		return 0, errors.New("another count was asked for")
	}
	return len(e.due), e.uncounted
}

func (e *eraser) Erase(ctx context.Context, who grn.GRN) error {
	e.tried = append(e.tried, who)
	if _, bounded := ctx.Deadline(); !bounded {
		return errors.New("a try without an end")
	}
	if e.fails[who] == nil {
		e.due = slices.DeleteFunc(slices.Clone(e.due), func(g grn.GRN) bool { return g == who })
	}
	return e.fails[who]
}

// TestErasing_GoesOnPastWhatIsStuck: one account that cannot be erased
// keeps no other from it, the count is told before a look and after each
// account, and one held back by an organization is tried again an hour
// later.
func TestErasing_GoesOnPastWhatIsStuck(t *testing.T) {
	ada, bob, eve := grn.New("root", "user", "ada"), grn.New("root", "user", "bob"), grn.New("root", "user", "eve")
	accounts := &eraser{due: []grn.GRN{ada, bob, eve}, fails: map[grn.GRN]error{
		ada: &account.LastOwnerError{Organizations: []account.Owned{{GRN: grn.Org("acme")}}},
		bob: errors.New("the database is away"),
	}}
	now := time.Now()
	var stuck []int
	var failed []grn.GRN
	erasing := account.NewErasing(accounts, func(n int) { stuck = append(stuck, n) },
		func(who grn.GRN, _ error) { failed = append(failed, who) }, func() time.Time { return now })
	look := func(tried []grn.GRN, told ...int) {
		t.Helper()
		accounts.tried, stuck = nil, nil
		erasing.Look(t.Context())
		assert.Equal(t, tried, accounts.tried)
		assert.Equal(t, told, stuck)
	}

	look([]grn.GRN{ada, bob, eve}, 3, 3, 3, 2)
	assert.Equal(t, []grn.GRN{ada, bob}, failed)
	now = now.Add(time.Minute)
	look([]grn.GRN{bob}, 2, 2)
	now = now.Add(account.LookedAgainAfter)
	look([]grn.GRN{ada, bob}, 2, 2, 2)

	accounts.uncounted = errors.New("the database is away")
	look([]grn.GRN{bob}, account.StuckUnknown, account.StuckUnknown)

	accounts.uncounted, accounts.fails = nil, nil
	now = now.Add(account.LookedAgainAfter)
	look([]grn.GRN{ada, bob}, 2, 1, 0)
}

// TestReadLedger_RefusesWhatIsNotWhole: an empty or a cut file would take
// every deletion back.
func TestReadLedger_RefusesWhatIsNotWhole(t *testing.T) {
	for _, file := range []string{"", "{}", `{"waiting":[],"events":[]}`, `{"waiting":[`} {
		_, err := account.ReadLedger(strings.NewReader(file))
		assert.Error(t, err, file)
	}
	_, err := account.ReadLedger(strings.NewReader(`{"waiting":[],"events":[],"owners":{}}`))
	assert.NoError(t, err)
}
