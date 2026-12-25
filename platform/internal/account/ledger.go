package account

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Ledger is what a database says of the deletions of its accounts. A
// backup restored in that database's place says what stood when it was
// made, so the ledger is saved before and restored into it after.
type Ledger struct {
	// Waiting are the accounts whose deletion was asked for.
	Waiting []Waiting `json:"waiting"`
	// Events are the records of deletions asked for, taken back and
	// carried out.
	Events []LedgerEvent `json:"events"`
	// Owners are the active owners of each organization, by its GRN.
	Owners map[string][]string `json:"owners"`
}

// Waiting is an account whose deletion was asked for.
type Waiting struct {
	Account   string     `json:"account"`
	AskedAt   time.Time  `json:"asked_at"`
	DueAt     time.Time  `json:"due_at"`
	StartedAt *time.Time `json:"started_at,omitempty"`
}

// LedgerEvent is one record of the deletion of an account.
type LedgerEvent struct {
	Account string    `json:"account"`
	Change  string    `json:"change"`
	At      time.Time `json:"at"`
}

// EventDeleted is the change of the one record an erased account leaves.
const EventDeleted = "deleted"

// ReadLedger reads a ledger as `garam account-deletion save` wrote it.
func ReadLedger(r io.Reader) (Ledger, error) {
	var l Ledger
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil {
		return Ledger{}, errorx.Wrap(err, "read the ledger", errorx.KindInvalidArgument)
	}
	if l.Waiting == nil || l.Events == nil || l.Owners == nil {
		return Ledger{}, errorx.New(errorx.KindInvalidArgument, "the ledger says nothing of waiting, events or owners")
	}
	return l, nil
}

// Lost is the ledger to restore where the replaced database's is lost, l
// being the restored one's own: everybody who asked may have taken it back
// since, so each is given the whole wait from now, and erased are the
// accounts somebody established to have been erased.
func (l Ledger) Lost(now time.Time, erased []string) Ledger {
	waiting := make([]Waiting, len(l.Waiting))
	for i, w := range l.Waiting {
		if w.StartedAt == nil {
			w.DueAt = now.Add(user.DeletionWait)
		}
		waiting[i] = w
	}
	l.Waiting = waiting
	for _, who := range erased {
		l.Events = append(l.Events, LedgerEvent{Account: who, Change: EventDeleted, At: now})
	}
	return l
}

// Restorer brings a restored database to what a ledger says.
type Restorer interface {
	Eraser
	// Ledger is what the database says.
	Ledger(ctx context.Context) (Ledger, error)
	// Restore takes back every deletion that stands and l does not name,
	// and makes stand those it does: the accounts waiting are cut off until
	// their date, and those recorded as deleted are due with no way back.
	// An organization one of them alone owns is given the owners l names.
	// Run again it changes nothing more. No account may be in use meanwhile.
	Restore(ctx context.Context, l Ledger) error
}

// Left is an account that could not be erased.
type Left struct {
	Account grn.GRN
	Err     error
}

// Restore restores l and erases every account that is due then, and
// answers those that could not be.
func Restore(ctx context.Context, accounts Restorer, l Ledger) (erased int, left []Left, err error) {
	if err := accounts.Restore(ctx, l); err != nil {
		return 0, nil, err
	}
	due, err := accounts.Due(ctx)
	if err != nil {
		return 0, nil, err
	}
	for _, who := range due {
		if err := accounts.Erase(ctx, who); err != nil {
			left = append(left, Left{who, err})
			continue
		}
		erased++
	}
	return erased, left, nil
}
