package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// What Cowork declares of its columns that can name a person or an
// organization: the row goes, or the value does (ADR-0467 decision 15).
// What a person wrote for an organization stays under their identifier,
// which names nobody once the account is gone (garam ADR-0420 decision
// 9), and is not listed. $1 is the identifiers erased.
var declaredOfPerson = []string{
	// The rows others hold of the person's copies of pages go with the
	// copies: the base takes them back by the link.
	`INSERT INTO cowork_events (kind, reader_grn, link, locator)
	 SELECT 'gone', '', 'grn:root/iam/document/' || id::text, '*' FROM cowork_copies WHERE owner_grn = ANY($1::text[])`,
	`DELETE FROM cowork_copies WHERE owner_grn = ANY($1::text[])`,
	`DELETE FROM cowork_notices WHERE user_grn = ANY($1::text[])`,
	`DELETE FROM cowork_task_laters WHERE user_grn = ANY($1::text[])`,
	`DELETE FROM cowork_draft_keys WHERE user_grn = ANY($1::text[])`,
	`DELETE FROM cowork_errand_pages WHERE owner_grn = ANY($1::text[])`,
	`UPDATE cowork_errands SET bot_name = '', bot_look = NULL
	 WHERE owner_grn = ANY($1::text[]) AND (bot_name <> '' OR bot_look IS NOT NULL)`,
	`DELETE FROM cowork_events WHERE reader_grn = ANY($1::text[])`,
	`DELETE FROM cowork_room_members WHERE member_grn = ANY($1::text[])`,
	`DELETE FROM cowork_shares WHERE recipient_grn = ANY($1::text[])`,
}

// In the order their foreign keys allow. A file's objects are left on the
// list of those to delete, which the deleting of its pieces writes.
var declaredOfOrg = slices.Concat([]string{
	// Every page first, the less deep before the deeper, which is the order
	// every transaction locks pages in, so that a write still on its way
	// waits rather than meet this in a circle.
	`WITH RECURSIVE deep AS (
		SELECT c.id, 0 AS depth FROM cowork_nodes c WHERE c.org_grn = ANY($1::text[]) AND c.parent_id IS NULL
		UNION ALL
		SELECT c.id, d.depth + 1 FROM deep d JOIN cowork_nodes c ON c.parent_id = d.id
	)
	SELECT 1 FROM cowork_nodes n JOIN deep d ON d.id = n.id ORDER BY d.depth, n.id FOR UPDATE OF n`,
}, beforePages, []string{
	`DELETE FROM cowork_nodes WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_blob_pieces WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_blobs WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_page_bytes WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_task_page_changes WHERE org_grn = ANY($1::text[])`,
})

// beforePages is what goes before the pages it points at does.
var beforePages = []string{
	`DELETE FROM cowork_errand_events WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_errands WHERE org_grn = ANY($1::text[])`,
	// An errand of a task keeps what it read and was let have here too.
	`DELETE FROM cowork_errand_reads WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_errand_pages WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_events WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_draft_keys WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_bot_writes WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_pins WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_publications WHERE org_grn = ANY($1::text[])`,
}

// pagesAtOnce is how many pages of an organization one transaction erases.
const pagesAtOnce = 2000

// The deepest pages first, so that every page under one chosen is chosen
// with it or before it.
const erasePages = `WITH RECURSIVE deep AS (
		SELECT c.id, 0 AS depth FROM cowork_nodes c WHERE c.org_grn = ANY($1::text[]) AND c.parent_id IS NULL
		UNION ALL
		SELECT c.id, d.depth + 1 FROM deep d JOIN cowork_nodes c ON c.parent_id = d.id
	)
	DELETE FROM cowork_nodes WHERE id IN (SELECT id FROM deep ORDER BY depth DESC, id LIMIT $2)`

var _ orgservice.Erasure = (*Store)(nil)

// keptBack is how near its end the time given to Erase is when no further
// pages are begun on.
const keptBack = 10 * time.Second

// Erase implements orgservice.Erasure by running what Cowork declared. An
// organization of more pages than one transaction takes in time loses its
// deepest first, a transaction at a time, until none are left or the time
// of ctx is nearly over, and is not done while more are left.
func (s *Store) Erase(ctx context.Context, sub orgservice.Subject) (bool, error) {
	for {
		done := false
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
			done, err = s.eraseStep(ctx, tx, sub)
			return err
		})
		if err != nil {
			return false, pgxerr.Classify(err, "erase from cowork", nil, nil)
		}
		if end, bounded := ctx.Deadline(); done || bounded && time.Until(end) < keptBack {
			return done, nil
		}
	}
}

// eraseStep erases the deepest pagesAtOnce pages of an organization that
// has more, and all that is left of sub otherwise, which is done.
func (s *Store) eraseStep(ctx context.Context, tx pgx.Tx, sub orgservice.Subject) (bool, error) {
	if sub.Org {
		// Before any page: a move holds this while it locks pages.
		if err := db.New(tx).LockMoves(ctx, sub.GRN.String()); err != nil {
			return false, err
		}
		var left bool
		if err := tx.QueryRow(ctx, `SELECT count(*) > $2 FROM (SELECT 1 FROM cowork_nodes WHERE org_grn = $1 LIMIT $2 + 1) n`,
			sub.GRN.String(), pagesAtOnce).Scan(&left); err != nil {
			return false, err
		}
		if left {
			ids := []string{sub.GRN.String()}
			for _, sql := range beforePages {
				if _, err := tx.Exec(ctx, sql, ids); err != nil {
					return false, err
				}
			}
			_, err := tx.Exec(ctx, erasePages, ids, pagesAtOnce)
			return false, err
		}
	}
	return true, s.EraseDeclared(ctx, tx, sub)
}

// EraseDeclared implements orgservice.Erasure.
func (s *Store) EraseDeclared(ctx context.Context, tx pgx.Tx, sub orgservice.Subject) error {
	statements := declaredOfPerson
	if sub.Org {
		statements = declaredOfOrg
	}
	ids := []string{sub.GRN.String()}
	for _, b := range sub.Bots {
		ids = append(ids, b.String())
	}
	for _, sql := range statements {
		if _, err := tx.Exec(ctx, sql, ids); err != nil {
			return pgxerr.Classify(err, "erase from cowork", nil, nil)
		}
	}
	return nil
}
