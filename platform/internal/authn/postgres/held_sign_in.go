package postgres

import (
	"context"
	"crypto/sha256"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// HeldSignInStore implements authn.HeldSignInStore against PostgreSQL.
type HeldSignInStore struct {
	pool *pgxpool.Pool
}

var _ authn.HeldSignInStore = (*HeldSignInStore)(nil)

// NewHeldSignInStore constructs a Postgres-backed authn.HeldSignInStore.
func NewHeldSignInStore(pool *pgxpool.Pool) *HeldSignInStore { return &HeldSignInStore{pool: pool} }

func heldHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Hold implements authn.HeldSignInStore.
func (s *HeldSignInStore) Hold(ctx context.Context, token string, h authn.HeldSignIn) error {
	var addFor pgtype.UUID
	if h.AddFor != "" {
		var err error
		if addFor, err = signInID(h.AddFor); err != nil {
			return err
		}
	}
	address, relayed := addressColumns(h.Address)
	return inTx(ctx, s.pool, "hold sign-in", func(_ pgx.Tx, q *db.Queries) error {
		if err := q.PruneHeldSignIns(ctx); err != nil {
			return err
		}
		return q.HoldSignIn(ctx, db.HoldSignInParams{TokenHash: heldHash(token), Kind: string(h.SignIn.Kind),
			ValueHash: h.SignIn.Hash[:], FormerGrn: former(h.SignIn), Nickname: h.Nickname,
			AddressHash: address, AddressRelayed: relayed, AddressVouched: h.Address != nil && h.Address.Vouched,
			ReturnPath: h.ReturnPath, AddFor: addFor, TtlSeconds: authn.HeldSignInTTL.Seconds()})
	})
}

// Held implements authn.HeldSignInStore.
func (s *HeldSignInStore) Held(ctx context.Context, token string) (authn.HeldSignIn, error) {
	row, err := db.New(s.pool).GetHeldSignIn(ctx, heldHash(token))
	if err != nil {
		return authn.HeldSignIn{}, pgxerr.Classify(err, "read held sign-in", authn.ErrHeldSignInNotFound, nil)
	}
	h := authn.HeldSignIn{SignIn: authn.SignIn{Kind: authn.SignInKind(row.Kind), Hash: [sha256.Size]byte(row.ValueHash)},
		Nickname: row.Nickname, ReturnPath: row.ReturnPath, ExpiresAt: row.ExpiresAt.Time}
	if row.FormerGrn.Valid {
		if h.SignIn.Former, err = grn.Parse(row.FormerGrn.String); err != nil {
			return authn.HeldSignIn{}, errorx.Wrap(err, "held sign-in former grn", errorx.KindInternal)
		}
	}
	if row.AddressHash != nil {
		h.Address = &authn.VerifiedAddress{Hash: [sha256.Size]byte(row.AddressHash),
			Relayed: row.AddressRelayed, Vouched: row.AddressVouched}
	}
	if row.AddFor.Valid {
		h.AddFor = uuid.UUID(row.AddFor.Bytes).String()
	}
	return h, nil
}

// Drop implements authn.HeldSignInStore.
func (s *HeldSignInStore) Drop(ctx context.Context, token string) error {
	_, err := db.New(s.pool).SpendHeldSignIn(ctx, heldHash(token))
	return pgxerr.Classify(err, "drop held sign-in", nil, nil)
}

// SignUp implements authn.HeldSignInStore.
func (s *HeldSignInStore) SignUp(ctx context.Context, token string, a authn.Account, open authn.Opening) error {
	return s.spend(ctx, token, "sign up with a held sign-in", func(tx pgx.Tx, q *db.Queries) error {
		if err := InsertAccount(ctx, tx, a); err != nil {
			return err
		}
		return createOpening(ctx, q, open)
	})
}

// SignIn implements authn.HeldSignInStore.
func (s *HeldSignInStore) SignIn(ctx context.Context, token string, open authn.Opening) error {
	return s.spend(ctx, token, "sign in with a held sign-in", func(_ pgx.Tx, q *db.Queries) error {
		return createOpening(ctx, q, open)
	})
}

// Add implements authn.HeldSignInStore.
func (s *HeldSignInStore) Add(ctx context.Context, token string, on *authn.Session, a authn.SignInAddition) error {
	return inTx(ctx, s.pool, "add a held sign-in", func(_ pgx.Tx, q *db.Queries) error {
		// Before what is held, which signing out takes after the sign-in.
		if err := lockForChange(ctx, q, on); err != nil {
			return err
		}
		if err := spendHeld(ctx, q, token); err != nil {
			return err
		}
		return addSignIn(ctx, q, on.User, a)
	})
}

// spend does what a held sign-in allows in the transaction that spends it.
func (s *HeldSignInStore) spend(ctx context.Context, token, op string, do func(pgx.Tx, *db.Queries) error) error {
	// A sign-in that ends takes what was held for it, and may wait for this.
	return again(ctx, func() error {
		return inTx(ctx, s.pool, op, func(tx pgx.Tx, q *db.Queries) error {
			if err := spendHeld(ctx, q, token); err != nil {
				return err
			}
			return do(tx, q)
		})
	})
}

func spendHeld(ctx context.Context, q *db.Queries, token string) error {
	spent, err := q.SpendHeldSignIn(ctx, heldHash(token))
	if err == nil && spent == 0 {
		err = authn.ErrHeldSignInNotFound
	}
	return err
}
