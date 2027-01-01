package account

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Ledger is what a database says of the deletions of its accounts and
// organizations. A backup restored in that database's place says what
// stood when it was made, so the ledger is saved before and restored into
// it after.
type Ledger struct {
	Source
	// ID names this ledger. The database it was saved from keeps it.
	ID uuid.UUID `json:"id"`
	// SavedAt is when, by the clock of the database.
	SavedAt time.Time `json:"saved_at"`
	// Waiting are the accounts whose deletion was asked for.
	Waiting []Waiting `json:"waiting"`
	// Events are the records of deletions asked for, taken back and
	// carried out.
	Events []LedgerEvent `json:"events"`
	// Organizations are all there were.
	Organizations []Organization `json:"organizations"`
}

// Source is which database a ledger is of. A backup says of itself what
// the database it was made of does.
type Source struct {
	// Environment is the address the deployment is reached at
	// (GARAM_IDENTITY_ISSUER).
	Environment string `json:"environment"`
	// Began is when the database was first migrated, to the microsecond.
	Began time.Time `json:"began"`
}

func (s Source) is(other Source) bool {
	return s.Environment == other.Environment && s.Began.Equal(other.Began)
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

// Organization is one organization with its active owners. Another may
// take its GRN once it is deleted, so it is the same one only where
// CreatedAt is the same too.
type Organization struct {
	GRN       string    `json:"grn"`
	CreatedAt time.Time `json:"created_at"`
	Owners    []string  `json:"owners"`
}

func (o Organization) is(other Organization) bool {
	return o.GRN == other.GRN && o.CreatedAt.Equal(other.CreatedAt)
}

// ReadLedger reads a ledger as `garam account-deletion save` wrote it.
func ReadLedger(r io.Reader) (Ledger, error) {
	var l Ledger
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil {
		return Ledger{}, errorx.Wrap(err, "read the ledger", errorx.KindInvalidArgument)
	}
	if l.ID == uuid.Nil || l.SavedAt.IsZero() || l.Began.IsZero() || l.Waiting == nil || l.Events == nil || l.Organizations == nil {
		return Ledger{}, errorx.New(errorx.KindInvalidArgument, "the ledger is not whole")
	}
	return l, nil
}

// Restored is a database a backup was restored into, before a ledger is.
type Restored struct {
	Source
	// Now is its clock.
	Now time.Time
	// SavedFrom are the ledgers saved from it, and Carried those restored
	// into it to the end.
	SavedFrom, Carried []uuid.UUID
	// NewestAt is when the last of its accounts and organizations was made.
	NewestAt time.Time
	// Accounts are the GRNs of all its accounts.
	Accounts []string
	Waiting  []Waiting
	Events   []LedgerEvent
	// Organizations names each owner who is active or was suspended by
	// asking for deletion alone.
	Organizations []Organization
}

// Refusals of a ledger.
var (
	ErrOtherSource = errorx.New(errorx.KindFailedPrecondition,
		"the ledger was saved from a database of another environment, or from another database")
	ErrSavedHere = errorx.New(errorx.KindFailedPrecondition,
		"the ledger was saved from this very database, and not from the one the backup replaces: delete the file and never use it, not on this backup restored again either")
	ErrCarried = errorx.New(errorx.KindFailedPrecondition,
		"the ledger was restored into this database to the end: once more would undo what people chose since")
	ErrOlderLedger = errorx.New(errorx.KindFailedPrecondition,
		"this database holds an account or an organization made after the ledger was saved: the ledger is of an earlier restore, or an api has run")
)

// openingWait is given on top of the time since a ledger was saved: nobody
// could sign in for a while before that, nor can until an api runs again.
const openingWait = 24 * time.Hour

// Plan is what restoring does to a database.
type Plan struct {
	// Ledger is the one it is of, or nil where that is lost.
	Ledger *Ledger
	// Events are the records to keep.
	Events []LedgerEvent
	// Delete are the organizations deleted since the backup.
	Delete []Organization
	// Keep are the accounts whose deletion was taken back.
	Keep []string
	// Wait are the accounts whose deletion stands until its date.
	Wait []Waiting
	// Erase are the accounts that are due.
	Erase []Waiting
	// HandOver are the organizations nobody but accounts of Wait and Erase
	// owns, each with the Owners it is given.
	HandOver []Organization
	// Ownerless are those nobody is known to be given to. While one is, no
	// account that owns it is erased.
	Ownerless []Ownerless
}

// Ownerless is an organization without an owner to give it to, and why.
type Ownerless struct {
	Organization string
	Why          string
}

// Plan is what makes of db what l says. Each account whose erasing had
// not begun as l was saved is given the time since and openingWait on top,
// so it has no less time to sign in and keep it than it was told. owners name, by its GRN, who is to own an
// organization l names no owner of that db knows.
func (l Ledger) Plan(db Restored, owners map[string][]string) (Plan, error) {
	switch {
	case slices.Contains(db.SavedFrom, l.ID):
		return Plan{}, ErrSavedHere
	case slices.Contains(db.Carried, l.ID):
		return Plan{}, ErrCarried
	case !l.is(db.Source):
		return Plan{}, ErrOtherSource
	case db.NewestAt.After(l.SavedAt):
		return Plan{}, ErrOlderLedger
	}
	closed := db.Now.Sub(l.SavedAt) + openingWait
	p := Plan{Ledger: &l, Events: l.Events}
	for _, o := range db.Organizations {
		if !slices.ContainsFunc(l.Organizations, o.is) {
			p.Delete = append(p.Delete, o)
		}
	}
	waiting := slices.Clone(l.Waiting)
	for i := range waiting {
		if waiting[i].StartedAt == nil {
			waiting[i].DueAt = waiting[i].DueAt.Add(closed)
		}
	}
	p.stand(db, waiting)
	for _, h := range db.Waiting {
		if !p.stands(h.Account) {
			p.Keep = append(p.Keep, h.Account)
		}
	}
	return p, p.giveOwners(db, l.Organizations, owners, "its owners since joined after the backup was made")
}

// PlanLost is Plan where the ledger is lost: everybody who asked may have
// taken it back since, so each is given the whole wait from now; erased
// are the accounts somebody established to have been erased, and nothing
// is known of the organizations.
func PlanLost(db Restored, erased []string, owners map[string][]string) (Plan, error) {
	p := Plan{Events: slices.Clone(db.Events)}
	for _, who := range erased {
		if p.recordsDeleted(who) {
			continue
		}
		if !slices.Contains(db.Accounts, who) {
			return Plan{}, errorx.New(errorx.KindInvalidArgument, fmt.Sprintf("no account %s is there to be erased", who))
		}
		p.Events = append(p.Events, LedgerEvent{Account: who, Change: EventDeleted, At: db.Now})
	}
	waiting := slices.Clone(db.Waiting)
	for i := range waiting {
		if waiting[i].StartedAt == nil {
			waiting[i].DueAt = db.Now.Add(user.DeletionWait)
		}
	}
	p.stand(db, waiting)
	return p, p.giveOwners(db, db.Organizations, owners, "no other owner is known")
}

func (p *Plan) recordsDeleted(who string) bool {
	return slices.ContainsFunc(p.Events, func(e LedgerEvent) bool { return e.Account == who && e.Change == EventDeleted })
}

// stand sorts waiting, and the accounts recorded as deleted that db holds
// still, into Wait and Erase.
func (p *Plan) stand(db Restored, waiting []Waiting) {
	for _, e := range p.Events {
		if e.Change == EventDeleted {
			waiting = slices.DeleteFunc(waiting, func(w Waiting) bool { return w.Account == e.Account })
			waiting = append(waiting, Waiting{Account: e.Account, AskedAt: e.At, DueAt: e.At, StartedAt: &e.At})
		}
	}
	slices.SortFunc(waiting, func(a, b Waiting) int { return cmp.Compare(a.Account, b.Account) })
	for _, w := range waiting {
		switch {
		case !slices.Contains(db.Accounts, w.Account):
		case w.DueAt.After(db.Now):
			p.Wait = append(p.Wait, w)
		default:
			p.Erase = append(p.Erase, w)
		}
	}
}

func (p *Plan) stands(who string) bool {
	is := func(w Waiting) bool { return w.Account == who }
	return slices.ContainsFunc(p.Wait, is) || slices.ContainsFunc(p.Erase, is)
}

// giveOwners finds the owners of each organization that stays and that
// only accounts whose deletion stands own: those known name, or else the
// ones named. why is what is said of one with neither.
func (p *Plan) giveOwners(db Restored, known []Organization, named map[string][]string, why string) error {
	mayOwn := func(who string) bool { return slices.Contains(db.Accounts, who) && !p.stands(who) }
	given := map[string]bool{}
	for _, o := range db.Organizations {
		if len(o.Owners) == 0 || slices.ContainsFunc(p.Delete, o.is) || slices.ContainsFunc(o.Owners, mayOwn) {
			continue
		}
		var owners []string
		if i := slices.IndexFunc(known, o.is); i >= 0 {
			owners = slices.DeleteFunc(slices.Clone(known[i].Owners), func(who string) bool { return !mayOwn(who) })
		}
		if len(owners) == 0 {
			for _, who := range named[o.GRN] {
				if !mayOwn(who) {
					return errorx.New(errorx.KindInvalidArgument, fmt.Sprintf("%s cannot own %s: no such account, or one being deleted", who, o.GRN))
				}
				owners = append(owners, who)
			}
			given[o.GRN] = len(owners) > 0
		}
		if len(owners) == 0 {
			p.Ownerless = append(p.Ownerless, Ownerless{Organization: o.GRN, Why: why})
			continue
		}
		p.HandOver = append(p.HandOver, Organization{GRN: o.GRN, CreatedAt: o.CreatedAt, Owners: owners})
	}
	for organization, owners := range named {
		// Run again, the same command finds what it gave.
		has := slices.ContainsFunc(db.Organizations, func(o Organization) bool {
			return o.GRN == organization && !slices.ContainsFunc(owners, func(who string) bool { return !slices.Contains(o.Owners, who) })
		}) && !slices.ContainsFunc(p.Delete, func(o Organization) bool { return o.GRN == organization })
		if !given[organization] && !has {
			return errorx.New(errorx.KindInvalidArgument, fmt.Sprintf("%s needs no owner named: it is not there, or has one", organization))
		}
	}
	return nil
}

// Restorer brings a restored database to what a ledger says.
type Restorer interface {
	Eraser
	// Save answers the ledger of the database, as of one moment, and has
	// the database keep its ID.
	Save(ctx context.Context, environment string) (Ledger, error)
	// Restored reads the database for a Plan.
	Restored(ctx context.Context, environment string) (Restored, error)
	// Restore does what p says short of erasing: the accounts of Erase are
	// due with no way back. It then ends every sign-in, of bots too, takes
	// every app connection and ends what garam's staff are allowed to
	// read, since one ended after the backup would be good again. No
	// account may be in use meanwhile.
	Restore(ctx context.Context, p Plan) error
	// Carried has the database keep that l was restored into it to the end.
	Carried(ctx context.Context, l Ledger) error
}

// Left is an account that could not be erased.
type Left struct {
	Account grn.GRN
	Err     error
}

// Restore does what p says and erases every account that is due then, and
// answers those that could not be. The ledger is restored to the end once
// none is left and every organization has an owner.
func Restore(ctx context.Context, accounts Restorer, p Plan) (erased int, left []Left, err error) {
	if err := accounts.Restore(ctx, p); err != nil {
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
	if p.Ledger != nil && len(left) == 0 && len(p.Ownerless) == 0 {
		err = accounts.Carried(ctx, *p.Ledger)
	}
	return erased, left, err
}
