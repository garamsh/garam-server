// Package postgres implements the policy feed's switch against
// PostgreSQL via jackc/pgx (ADR-0140 §10).
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
)

// Switch implements policyfeed.Switch against PostgreSQL.
type Switch struct {
	pool *pgxpool.Pool
}

// Compile-time check that Switch satisfies policyfeed.Switch.
var _ policyfeed.Switch = (*Switch)(nil)

// New constructs a Postgres-backed switch.
func New(pool *pgxpool.Pool) *Switch {
	return &Switch{pool: pool}
}

// lockSources takes SHARE on every table a trigger watches. A writer
// holds ROW EXCLUSIVE on its table from its statement's start until it
// commits, so this waits out any writer that read the feed as it was
// before the switch, and holds off the next until the switch commits.
const lockSources = `LOCK TABLE bots, group_members, groups, operators,
	operator_delegations, org_members, orgs,
	project_members, projects, users, installations, instances,
	bot_declarations, registered_bots, group_grants, cowork_nodes, cowork_shares IN SHARE MODE`

// backfill marks what policy_outbox_track marks for each insert into
// the six tables that own an entity. A member's row marks its user or
// bot, which those tables already name, each organization
// membership marks its role link, each group and project marks its
// scoped link, each installation and instance marks itself, and so
// does each live declared bot and each registered bot. Each bot marks
// its links, and so does each registration (ADR-0351), and each team's
// grant marks itself (ADR-0363). Each page marks itself, each listed page
// its listing and its restriction, each bot's home its restriction, each
// share its permit, and each organization its default role (ADR-0373).
// DISTINCT, since two rows of one identifier (bot_identifier_conflicts)
// name one entity, which ON CONFLICT takes once.
const backfill = `
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT DISTINCT t, id FROM (
	SELECT 'Iam::Org' AS t, grn AS id FROM orgs
	UNION ALL SELECT 'Iam::OrgMembers', grn FROM orgs
	UNION ALL SELECT 'Iam::Team', grn FROM groups
	UNION ALL SELECT 'Iam::Project', grn FROM projects
	UNION ALL SELECT 'Iam::User', grn FROM users
	UNION ALL SELECT 'Iam::Bot', grn FROM bots
	UNION ALL SELECT 'Iam::Operator', grn FROM operators
	UNION ALL SELECT 'Iam::Installation', grn FROM installations
	UNION ALL SELECT 'Iam::Instance', grn FROM instances
	UNION ALL SELECT 'Iam::Bot', grn FROM placed_bots
	UNION ALL SELECT 'Iam::Bot', grn FROM registered_bots
	UNION ALL SELECT 'Iam::RoleLink', org_grn || ' ' || user_grn FROM org_members
	UNION ALL SELECT 'Iam::ScopedRoleLink', grn FROM groups
	UNION ALL SELECT 'Iam::ScopedRoleLink', grn FROM projects
	UNION ALL SELECT 'Iam::BotLink', grn FROM bots
	UNION ALL SELECT 'Iam::BotLink', grn FROM placed_bots
	UNION ALL SELECT 'Iam::BotLink', grn FROM registered_bots
	UNION ALL SELECT 'Iam::TeamLink', group_grn || ' ' || resource_grn FROM group_grants
	UNION ALL SELECT 'Iam::Document', cowork_document_grn(org_grn, id) FROM cowork_nodes
	UNION ALL SELECT 'Iam::Listing', cowork_listing_grn(org_grn, id, role)
		FROM cowork_nodes, unnest(ARRAY['view', 'comment', 'edit', 'manage', 'page-view', 'page-comment', 'page-edit']) AS role WHERE listed_only
	UNION ALL SELECT 'Iam::DocumentAccess', 'restrict ' || cowork_document_grn(n.org_grn, n.id)
		FROM cowork_nodes n
		WHERE n.listed_only OR EXISTS (SELECT 1 FROM cowork_nodes m
			WHERE m.id = n.parent_id AND m.reserved = 'memory')
	UNION ALL SELECT 'Iam::DocumentAccess', 'default ' || grn FROM orgs
	UNION ALL SELECT 'Iam::DocumentAccess',
			CASE WHEN s.page_only THEN 'page ' ELSE 'share ' END || cowork_document_grn(n.org_grn, n.id) || ' ' || s.recipient_grn
		FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
) live
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1,
	set_aside_code = NULL, set_aside_reason = NULL, set_aside_at = NULL`

// countLive has each organization count one change more, which is what
// numberLive gives each mark of its own.
const countLive = `
INSERT INTO org_fences AS f (org_grn, marks) SELECT grn, 1 FROM orgs
ON CONFLICT (org_grn) DO UPDATE SET marks = f.marks + 1`

// numberLive keeps in org_marks, of what backfill marked, what the triggers
// number: what rights in an organization rest on. So a write names it, and
// waits for it, until the policy service has it again. It is one statement
// and not policy_outbox_mark of each, which would write an organization's
// row once for each of its members. Each waits since what was told last, as
// Stop threw away what had not been carried by then.
const numberLive = `
INSERT INTO org_marks (org_grn, entity_type, entity_id, number, generation, since)
SELECT live.org, live.t, live.id, f.marks, o.generation, f.told + 1
FROM (
	SELECT org_grn AS org, 'Iam::Team' AS t, grn AS id FROM groups
	UNION SELECT org_grn, 'Iam::ScopedRoleLink', grn FROM groups
	UNION SELECT org_grn, 'Iam::Project', grn FROM projects
	UNION SELECT org_grn, 'Iam::ScopedRoleLink', grn FROM projects
	UNION SELECT org_grn, 'Iam::RoleLink', org_grn || ' ' || user_grn FROM org_members
	UNION SELECT org_grn, 'Iam::User', user_grn FROM org_members
	UNION SELECT org_grn, 'Iam::Bot', grn FROM registered_bots
	UNION SELECT org_grn, 'Iam::BotLink', grn FROM registered_bots
	UNION SELECT org_grn, 'Iam::Bot', grn FROM bots
	UNION SELECT org_of_grn(grn), 'Iam::Bot', grn FROM placed_bots
	UNION SELECT org_of_grn(grn), 'Iam::BotLink', grn FROM placed_bots
	UNION SELECT org_of_grn(grn), 'Iam::Operator', grn FROM operators
	UNION SELECT org_of_grn(grn), 'Iam::Installation', grn FROM installations
	UNION SELECT org_of_grn(grn), 'Iam::Instance', grn FROM instances
	UNION SELECT org_of_grn(group_grn), 'Iam::TeamLink', group_grn || ' ' || resource_grn FROM group_grants
) live
JOIN org_fences f ON f.org_grn = live.org
JOIN policy_outbox o ON o.entity_type = live.t AND o.entity_id = live.id
ON CONFLICT (org_grn, entity_type, entity_id)
DO UPDATE SET number = EXCLUDED.number, generation = EXCLUDED.generation, settled_at = NULL,
	since = EXCLUDED.since`

// Start enables the feed and marks every live entity.
func (s *Switch) Start(ctx context.Context) (int64, error) {
	var marked int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockSources); err != nil {
			return pgxerr.Classify(err, "lock source tables", nil, nil)
		}
		if _, err := tx.Exec(ctx, `UPDATE policy_feed SET enabled = true`); err != nil {
			return pgxerr.Classify(err, "enable feed", nil, nil)
		}
		if _, err := tx.Exec(ctx, backfill); err != nil {
			return pgxerr.Classify(err, "mark live entities", nil, nil)
		}
		for _, statement := range []string{countLive, numberLive} {
			if _, err := tx.Exec(ctx, statement); err != nil {
				return pgxerr.Classify(err, "number the organizations' live entities", nil, nil)
			}
		}
		err := tx.QueryRow(ctx, `SELECT count(*) FROM policy_outbox`).Scan(&marked)
		return pgxerr.Classify(err, "count marks", nil, nil)
	})
	return marked, errorx.Wrap(err, "start policy feed")
}

// Stop disables the feed and empties the outbox. It takes the same
// locks as Start: a writer that read the feed as on would otherwise
// commit its mark after the delete, into a feed that is off.
func (s *Switch) Stop(ctx context.Context) (int64, error) {
	var removed int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockSources); err != nil {
			return pgxerr.Classify(err, "lock source tables", nil, nil)
		}
		if _, err := tx.Exec(ctx, `UPDATE policy_feed SET enabled = false`); err != nil {
			return pgxerr.Classify(err, "disable feed", nil, nil)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM policy_outbox`)
		if err != nil {
			return pgxerr.Classify(err, "empty outbox", nil, nil)
		}
		removed = tag.RowsAffected()
		if _, err := tx.Exec(ctx, `DELETE FROM org_marks`); err != nil {
			return pgxerr.Classify(err, "empty the organizations' marks", nil, nil)
		}
		return nil
	})
	return removed, errorx.Wrap(err, "stop policy feed")
}
