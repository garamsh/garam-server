package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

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
var declaredOfOrg = []string{
	// The locks a deletion of the organization takes, in its order, so that
	// a write still on its way waits rather than meet this in a circle:
	// what every move takes, every page, the less deep first, and the
	// organization's row.
	`SELECT pg_advisory_xact_lock(hashtextextended(g, 0)) FROM unnest($1::text[]) g`,
	`WITH RECURSIVE deep AS (
		SELECT c.id, 0 AS depth FROM cowork_nodes c WHERE c.org_grn = ANY($1::text[]) AND c.parent_id IS NULL
		UNION ALL
		SELECT c.id, d.depth + 1 FROM deep d JOIN cowork_nodes c ON c.parent_id = d.id
	)
	SELECT 1 FROM cowork_nodes n JOIN deep d ON d.id = n.id ORDER BY d.depth, n.id FOR UPDATE OF n`,
	`SELECT 1 FROM orgs WHERE grn = ANY($1::text[]) FOR UPDATE`,
	`DELETE FROM cowork_errand_events WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_errands WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_events WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_draft_keys WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_bot_writes WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_pins WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_publications WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_nodes WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_blob_pieces WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_blobs WHERE org_grn = ANY($1::text[])`,
	`DELETE FROM cowork_page_bytes WHERE org_grn = ANY($1::text[])`,
}

var _ orgservice.Erasure = (*Store)(nil)

// Erase implements orgservice.Erasure in one transaction, which runs what
// Cowork declared.
func (s *Store) Erase(ctx context.Context, sub orgservice.Subject) (bool, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return s.EraseDeclared(ctx, tx, sub) })
	if err != nil {
		return false, pgxerr.Classify(err, "erase from cowork", nil, nil)
	}
	return true, nil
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
