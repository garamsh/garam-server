package postgres

import (
	"bytes"
	"context"
	"crypto/subtle"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
)

// EmailCodeStore implements authn.EmailCodeStore against PostgreSQL.
type EmailCodeStore struct {
	pool *pgxpool.Pool
}

// Compile-time check that EmailCodeStore satisfies authn.EmailCodeStore.
var _ authn.EmailCodeStore = (*EmailCodeStore)(nil)

// NewEmailCodeStore constructs a Postgres-backed authn.EmailCodeStore.
func NewEmailCodeStore(pool *pgxpool.Pool) *EmailCodeStore { return &EmailCodeStore{pool: pool} }

// Issue implements authn.EmailCodeStore.
func (s *EmailCodeStore) Issue(ctx context.Context, r authn.EmailCodeRequest) error {
	flow, code := r.Flow.Hash(), r.Code.HashWith(r.Flow)
	address, counted := mail.HashOf(r.Address), mail.CountedAs(r.Address)
	client, inAll := r.Client, authn.CodesPerStrangers
	if r.Known {
		client, inAll = authn.Client{}, authn.CodesPerDeployment
	}
	issued, err := recordAttempt(ctx, s.pool, attemptKind{
		name: "email code",
		hasRoom: func(q *db.Queries) (bool, error) {
			return q.EmailCodeHasRoom(ctx, db.EmailCodeHasRoomParams{
				CountHash: counted[:], Known: r.Known, Client: client.Address, Network: client.Network,
				PerAddressHour: authn.CodesPerAddress.Hour, PerAddressDay: authn.CodesPerAddress.Day,
				PerClientHour: authn.CodesPerClient.Hour, PerClientDay: authn.CodesPerClient.Day,
				PerNetworkHour: authn.CodesPerNetwork.Hour, PerNetworkDay: authn.CodesPerNetwork.Day,
				InAllHour: inAll.Hour, InAllDay: inAll.Day,
			})
		},
		prune: func(q *db.Queries) error { return q.PruneEmailCodes(ctx) },
		insert: func(q *db.Queries) error {
			return q.InsertEmailCode(ctx, db.InsertEmailCodeParams{
				FlowHash: flow[:], CodeHash: code[:], AddressHash: address[:], CountHash: counted[:],
				Client: client.Address, Network: client.Network, Known: r.Known,
				TtlSeconds: authn.EmailCodeTTL.Seconds(),
			})
		},
	})
	if err != nil {
		return err
	}
	if !issued {
		return authn.ErrEmailCodeRateLimited
	}
	return nil
}

// Abandon implements authn.EmailCodeStore.
func (s *EmailCodeStore) Abandon(ctx context.Context, flow authn.EmailFlow) error {
	hash := flow.Hash()
	return pgxerr.Classify(db.New(s.pool).AbandonEmailCode(ctx, hash[:]), "abandon email code", nil, nil)
}

// Try implements authn.EmailCodeStore.
func (s *EmailCodeStore) Try(ctx context.Context, flow authn.EmailFlow, address mail.Address, code authn.EmailCode) error {
	hash := flow.Hash()
	row, err := db.New(s.pool).TryEmailCode(ctx, db.TryEmailCodeParams{FlowHash: hash[:], MaxTries: authn.MaxEmailCodeTries})
	if err != nil {
		return pgxerr.Classify(err, "try email code", authn.ErrCodeRejected, nil)
	}
	wantAddress, wantCode := mail.HashOf(address), code.HashWith(flow)
	if subtle.ConstantTimeCompare(row.AddressHash, wantAddress[:])&subtle.ConstantTimeCompare(row.CodeHash, wantCode[:]) != 1 {
		return authn.ErrCodeRejected
	}
	return nil
}

// GiveBack implements authn.EmailCodeStore.
func (s *EmailCodeStore) GiveBack(ctx context.Context, flow authn.EmailFlow) error {
	hash := flow.Hash()
	return pgxerr.Classify(db.New(s.pool).GiveBackEmailCodeTry(ctx, hash[:]), "give back email code try", nil, nil)
}

// SignUp implements authn.EmailCodeStore.
func (s *EmailCodeStore) SignUp(ctx context.Context, flow authn.EmailFlow, address mail.Address, a authn.Account, open authn.Opening) error {
	return s.spend(ctx, flow, address, "sign up with email", func(tx pgx.Tx, q *db.Queries) error {
		if err := InsertAccount(ctx, tx, a); err != nil {
			return err
		}
		return createOpening(ctx, q, open)
	})
}

// Reset implements authn.EmailCodeStore.
func (s *EmailCodeStore) Reset(ctx context.Context, flow authn.EmailFlow, address mail.Address, fresh authn.Verifier, open authn.Opening) error {
	// A reset ends every session, and so can be the one a deadlock ends.
	// The transaction did nothing then, the code unspent.
	return again(ctx, func() error { return s.reset(ctx, flow, address, fresh, open) })
}

func (s *EmailCodeStore) reset(ctx context.Context, flow authn.EmailFlow, address mail.Address,
	fresh authn.Verifier, open authn.Opening) error {
	return s.spend(ctx, flow, address, "reset password", func(_ pgx.Tx, q *db.Queries) error {
		user := open.User.String()
		if err := q.LockPassword(ctx, user); err != nil {
			return pgxerr.Classify(err, "lock password", nil, nil)
		}
		ways, err := q.ListSignIns(ctx, user)
		if err != nil {
			return pgxerr.Classify(err, "list sign-ins", nil, nil)
		}
		if err := authn.CheckReset(accountSignIns(ways), time.Now()); err != nil {
			return err
		}
		reset, err := q.ResetPassword(ctx, db.ResetPasswordParams{UserGrn: user, Verifier: string(fresh)})
		if err != nil {
			return pgxerr.Classify(err, "reset password", nil, nil)
		}
		if reset == 0 {
			return authn.ErrAccountAbsent
		}
		return createOpening(ctx, q, open)
	})
}

// Add implements authn.EmailCodeStore.
func (s *EmailCodeStore) Add(ctx context.Context, flow authn.EmailFlow, address mail.Address, on *authn.Session,
	a authn.SignInAddition) error {
	err := s.spend(ctx, flow, address, "add an address", func(_ pgx.Tx, q *db.Queries) error {
		if err := lockForChange(ctx, q, on); err != nil {
			return err
		}
		return addSignIn(ctx, q, on.User, a)
	})
	if errorx.KindOf(err) != errorx.KindUnknown {
		return err
	}
	return pgxerr.Classify(err, "add an address", nil, nil)
}

// spend does what flow's code allows in the transaction that spends it
// and every other code of address.
func (s *EmailCodeStore) spend(ctx context.Context, flow authn.EmailFlow, address mail.Address, action string,
	do func(pgx.Tx, *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, action, nil, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q, of, own := db.New(tx), mail.HashOf(address), flow.Hash()
	spent, err := q.SpendEmailCodes(ctx, of[:])
	if err != nil {
		return pgxerr.Classify(err, action, nil, nil)
	}
	if !slices.ContainsFunc(spent, func(hash []byte) bool { return bytes.Equal(hash, own[:]) }) {
		return authn.ErrCodeRejected
	}
	if err := do(tx, q); err != nil {
		return err
	}
	return pgxerr.Classify(tx.Commit(ctx), action, nil, nil)
}
