package postgres

import (
	"context"
	"crypto/rand"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.DraftKeys = (*Store)(nil)

// draftKeySize is the length of the AES-256 key a browser seals with.
const draftKeySize = 32

// DraftKey answers the key of person in org, making it where there is
// none.
func (s *Store) DraftKey(ctx context.Context, org, person grn.GRN) ([]byte, error) {
	var out []byte
	err := s.transact(ctx, "answer a draft key", func(tx pgx.Tx, q *queries) error {
		var err error
		out, err = q.draftKey(ctx, org, person)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := q.makeDraftKey(ctx, org, person); err != nil {
			return err
		}
		// Read back: a first asking that ran beside this one may have made
		// the key that stays.
		out, err = q.draftKey(ctx, org, person)
		if errors.Is(err, pgx.ErrNoRows) {
			// The member was removed meanwhile, and the row with them.
			return document.ErrDraftKeyNoMember
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// draftKey opens the stored key, pgx.ErrNoRows where there is none.
func (q *queries) draftKey(ctx context.Context, org, person grn.GRN) ([]byte, error) {
	row, err := q.GetDraftKey(ctx, db.GetDraftKeyParams{OrgGrn: org.String(), UserGrn: person.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, pgx.ErrNoRows
	}
	if err != nil {
		return nil, pgxerr.Classify(err, "read a draft key", nil, nil)
	}
	space, err := q.spaceKey(ctx, ofOrg(org), row.KeyVersion)
	if err != nil {
		return nil, err
	}
	sealing, err := space.Derive(seal.Drafts, uuidString(row.ID))
	if err != nil {
		return nil, err
	}
	key, err := sealing.Open(draftKeyPlace(org, person), row.DraftKey)
	return key, errorx.Wrap(err, colDraftKey)
}

func (q *queries) makeDraftKey(ctx context.Context, org, person grn.GRN) error {
	space, err := q.writeKey(ctx, ofOrg(org))
	if err != nil {
		return err
	}
	id := uuid.NewString()
	sealing, err := space.Derive(seal.Drafts, id)
	if err != nil {
		return err
	}
	key := make([]byte, draftKeySize)
	if _, err := rand.Read(key); err != nil {
		return errorx.Wrap(err, "make a draft key", errorx.KindInternal)
	}
	sealed, err := sealing.Seal(draftKeyPlace(org, person), key)
	if err != nil {
		return err
	}
	err = q.InsertDraftKey(ctx, db.InsertDraftKeyParams{
		ID: mustID(id), OrgGrn: org.String(), UserGrn: person.String(), DraftKey: sealed, KeyVersion: space.Version(),
	})
	// The one row it references is the membership.
	return pgxerr.Classify(err, "keep a draft key", document.ErrDraftKeyNoMember, nil)
}

// draftKeyPlace binds a sealed key to the person and the organization
// it is of, so a row moved to another does not open.
func draftKeyPlace(org, person grn.GRN) seal.Place {
	return seal.Place{Column: colDraftKey, Row: org.String() + " " + person.String()}
}
