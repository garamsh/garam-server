package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seal/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
)

// errNoKey is a row sealed under a version its owner no longer has.
var errNoKey = errorx.New(errorx.KindDataLoss, "cowork: the space key a value is sealed under is gone")

// ErrNotFetched ends a run of a transaction that needs a key fetched,
// after which Transact runs it again.
var ErrNotFetched = errorx.New(errorx.KindInternal, "cowork: a space key is not fetched yet")

// Keys are the space keys as one operation reads them, in its
// transaction where it has one, and are not shared between goroutines.
// They implement seal.Keys.
type Keys struct {
	q    *db.Queries
	ring *seal.Keyring
	// wrapped are the space keys read so far.
	wrapped map[seal.Owner]map[int32]string
	// writes are the keys this transaction holds to write under.
	writes map[seal.Owner]seal.SpaceKey
	// fetched are the keys fetched for a transaction before it began,
	// nil outside one, and missing those it turned out to need beside
	// them (KeySpace.Transact).
	fetched map[keyNeed]fetchedKey
	missing []keyNeed
}

var _ seal.Keys = (*Keys)(nil)

// keyNeed is a space key to have the root key open, or to have made
// where its version is 0.
type keyNeed struct {
	owner   seal.Owner
	version int32
	wrapped string
}

// fetchedKey is what the root key answered, for a key made the error
// alone.
type fetchedKey struct {
	key seal.SpaceKey
	err error
}

func newKeys(q *db.Queries, ring *seal.Keyring) *Keys {
	return &Keys{q: q, ring: ring, wrapped: map[seal.Owner]map[int32]string{}, writes: map[seal.Owner]seal.SpaceKey{}}
}

// Missing says whether this run needs a key that was not fetched for
// it, so that a caller that went past ErrNotFetched still answers it.
func (k *Keys) Missing() bool { return len(k.missing) > 0 }

// fetch has the root key open or wrap what need names, outside a
// transaction. A root key that is gone opens no key, as a broken wrapped
// key does not, and is told from one by whether it still wraps: its error
// is never that of a key that is lost.
func (k *Keys) fetch(ctx context.Context, need keyNeed) fetchedKey {
	if need.version == 0 {
		return fetchedKey{err: k.make(ctx, need.owner, 1)}
	}
	key, err := k.ring.Open(ctx, need.owner, need.version, need.wrapped)
	if errorx.IsKind(err, errorx.KindDataLoss) {
		if reach := k.ring.Reach(ctx); reach != nil {
			err = reach
		}
	}
	return fetchedKey{key: key, err: err}
}

// obtain answers what need names: from memory, from what was fetched
// for the transaction, or, outside one, from the root key.
func (k *Keys) obtain(ctx context.Context, need keyNeed) (seal.SpaceKey, error) {
	if key, ok := k.ring.Opened(need.owner, need.version, need.wrapped); ok {
		return key, nil
	}
	got, ok := k.fetched[need]
	switch {
	case ok:
	case k.fetched == nil:
		got = k.fetch(ctx, need)
	default:
		k.missing = append(k.missing, need)
		return seal.SpaceKey{}, ErrNotFetched
	}
	return got.key, got.err
}

// Version answers a version of owner's key.
func (k *Keys) Version(ctx context.Context, owner seal.Owner, version int32) (seal.SpaceKey, error) {
	wrapped, ok := k.wrapped[owner][version]
	if !ok {
		rows, err := k.q.ListSpaceKeys(ctx, owner.GRN)
		if err != nil {
			return seal.SpaceKey{}, pgxerr.Classify(err, "read the space keys", nil, nil)
		}
		held := make(map[int32]string, len(rows))
		for _, r := range rows {
			held[r.Version] = r.Wrapped
		}
		k.wrapped[owner] = held
		if wrapped, ok = held[version]; !ok {
			return seal.SpaceKey{}, errNoKey
		}
	}
	return k.obtain(ctx, keyNeed{owner, version, wrapped})
}

// Write answers the key owner's writes seal under, the latest version,
// made where the owner has none. The transaction holds its row, so the
// version is not deleted before what it sealed is committed.
func (k *Keys) Write(ctx context.Context, owner seal.Owner) (seal.SpaceKey, error) {
	if key, ok := k.writes[owner]; ok {
		return key, nil
	}
	row, err := k.q.LockSpaceKey(ctx, owner.GRN)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := k.obtain(ctx, keyNeed{owner: owner}); err != nil {
			return seal.SpaceKey{}, err
		}
		// Another process may have made it first; its key is the one.
		row, err = k.q.LockSpaceKey(ctx, owner.GRN)
	}
	if err != nil {
		return seal.SpaceKey{}, pgxerr.Classify(err, "read the space key", nil, nil)
	}
	key, err := k.obtain(ctx, keyNeed{owner, row.Version, row.Wrapped})
	if err != nil {
		return seal.SpaceKey{}, err
	}
	k.writes[owner] = key
	return key, nil
}

// SealsWords implements seal.Keys.
func (k *Keys) SealsWords() bool { return k.ring.SealsWords() }

// make makes a version of owner's key, unless there is one.
func (k *Keys) make(ctx context.Context, owner seal.Owner, version int32) error {
	wrapped, err := k.ring.New(ctx, owner, version)
	if err != nil {
		return err
	}
	name := pgtype.Text{String: owner.GRN, Valid: true}
	p := db.InsertSpaceKeyParams{Version: version, Wrapped: wrapped}
	if owner.Person {
		p.UserGrn = name
	} else {
		p.OrgGrn = name
	}
	_, err = k.q.InsertSpaceKey(ctx, p)
	return pgxerr.Classify(err, "keep a space key", nil, nil)
}
