package postgres

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
)

// Store implements policyfeed.Store against PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// Compile-time check that Store satisfies policyfeed.Store.
var _ policyfeed.Store = (*Store)(nil)

// NewStore constructs a Postgres-backed delivery store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// mark is one outbox row as a pass read it.
type mark struct {
	entity     policyfeed.Entity
	generation int64
	class      markClass
	// state is what the owners hold of an entity's mark, and restriction
	// what a page's restriction says.
	state       *policyfeed.State
	restriction policyfeed.DocumentAccess
}

// markClass is when in a pass a mark is sent (ADR-0507).
type markClass int

const (
	// markShuts is a restriction put on.
	markShuts markClass = iota
	// markEntity is an entity but a page, and every kind of link.
	markEntity
	// markPage is a page.
	markPage
	// markAccess is a page's share and an organization's default role.
	markAccess
	// markLifts is a restriction taken off.
	markLifts
)

// holdFeed locks the feed's row, and skips it when another replica
// holds the lock, so one replica delivers at a time.
const holdFeed = `SELECT enabled FROM policy_feed FOR UPDATE SKIP LOCKED`

// readMarks reads a batch of pending marks and, as of the same moment,
// what the entities and the restrictions among them now are, in the order
// they are sent, so that a batch cut at the limit never leaves a page open
// to somebody neither its old sharing nor its new one lets in (ADR-0507):
//
//   - a restriction put on goes first, before the pages it shuts;
//   - then who is in which listing, which a restriction reads, before a
//     page comes under it;
//   - then the pages, each after every page above it that is pending, so
//     none hangs for a while from a page that is yet to be shut in
//     another. The pending pages above those of the batch are read with
//     them, and a batch that outgrows the limit is cut from below;
//   - then the shares and the default roles: a principal whose role is
//     lowered leaves the listing of the higher role before a permit is
//     touched, and one whose role is raised is given nothing before the
//     listing says so;
//   - last a restriction taken off, once the page is where its sharing
//     says.
//
// One statement reads it all, since a statement sees one moment: a page's
// place read after its mark could be one that a mark this batch does not
// hold has yet to shut.
const readMarks = `
WITH RECURSIVE classed AS (
	SELECT o.entity_type, o.entity_id, o.generation,
		CASE WHEN o.entity_type = 'Iam::Document' THEN 2
		     WHEN o.entity_type <> 'Iam::DocumentAccess' THEN 1
		     WHEN o.entity_id NOT LIKE 'restrict %' THEN 3
		     WHEN EXISTS (SELECT 1 FROM policy_document_restrict_state(o.entity_id) r
		                  WHERE r.listed OR r.home_bot IS NOT NULL) THEN 0
		     ELSE 4 END AS class
	FROM policy_outbox o WHERE o.set_aside_at IS NULL
), picked AS MATERIALIZED (
	SELECT * FROM classed ORDER BY class, entity_type, entity_id LIMIT $1
), chain AS (
	SELECT p.entity_id AS page, n.id, n.parent_id, n.org_grn, 0 AS up
	FROM picked p JOIN cowork_nodes n ON n.id = cowork_document_id(p.entity_id)
	WHERE p.class = 2
	UNION ALL
	SELECT c.page, n.id, n.parent_id, n.org_grn, c.up + 1
	FROM chain c JOIN cowork_nodes n ON n.id = c.parent_id
), placed AS MATERIALIZED (
	SELECT DISTINCT cowork_document_grn(org_grn, id) AS page,
		max(up) OVER (PARTITION BY page) - up AS depth
	FROM chain
), batch AS MATERIALIZED (
	SELECT b.*, coalesce(l.depth, 0) AS depth FROM (
		SELECT * FROM picked
		UNION
		SELECT 'Iam::Document', o.entity_id, o.generation, 2
		FROM placed l JOIN policy_outbox o ON o.entity_type = 'Iam::Document' AND o.entity_id = l.page
		WHERE o.set_aside_at IS NULL
	) b LEFT JOIN placed l ON b.class = 2 AND l.page = b.entity_id
	ORDER BY class, depth, entity_type, entity_id LIMIT $1
)
SELECT b.entity_type, b.entity_id, b.generation, b.class,
	coalesce(r.listed, false), r.home_bot, r.home_owner,
	s.held, s.org, s.members, s.parent_types, s.parent_ids, s.operations, s.author,
	CASE WHEN b.entity_type = 'Iam::Bot'
	     THEN (SELECT g.owner_grn FROM registered_bots g WHERE g.grn = b.entity_id) END
FROM batch b
LEFT JOIN LATERAL policy_document_restrict_state(b.entity_id) r ON b.class IN (0, 4)
LEFT JOIN LATERAL (SELECT true AS held, e.* FROM policy_entity_state(b.entity_type, b.entity_id) e) s ON b.class IN (1, 2)
ORDER BY b.class, b.depth, b.entity_type, b.entity_id`

const readState = `SELECT org, members, parent_types, parent_ids,
	operations, author FROM policy_entity_state($1, $2)`

// readBotOwner is the member a registered bot acts for. A bot with no
// registration is declared by its organization and has no owner.
const readBotOwner = `SELECT owner_grn FROM registered_bots WHERE grn = $1`

const nextSequence = `SELECT nextval('policy_feed_sequence')`

// dropMarks deletes each mark still at the generation the pass read.
const dropMarks = `
DELETE FROM policy_outbox o
USING unnest($1::text[], $2::text[], $3::bigint[]) AS d(t, i, g)
WHERE o.entity_type = d.t AND o.entity_id = d.i AND o.generation = d.g`

// setAsideMarks records the refusal of each link's mark still at the
// generation the pass read. A mark that was written again meanwhile is
// pending again, and the pass that reads it sends the link anew.
const setAsideMarks = `
UPDATE policy_outbox o
SET set_aside_code = d.c, set_aside_reason = d.r, set_aside_at = now()
FROM unnest($1::text[], $2::text[], $3::bigint[], $4::text[], $5::text[])
	AS d(t, i, g, c, r)
WHERE o.entity_type = d.t AND o.entity_id = d.i AND o.generation = d.g`

// settleOrgMarks says of each mark the pass carried, or found refused for
// good, that nobody waits for it any more (org_marks, ADR-0473).
const settleOrgMarks = `
UPDATE org_marks m SET generation = NULL, settled_at = clock_timestamp()
FROM unnest($1::text[], $2::text[], $3::bigint[]) AS d(t, i, g)
WHERE m.entity_type = d.t AND m.entity_id = d.i AND m.generation <= d.g`

// settleCarried settles the marks that are not in policy_outbox any more,
// or were refused there: a server of before carried them, which does not
// say so in org_marks. A row somebody holds is left for the next time.
const settleCarried = `
WITH carried AS MATERIALIZED (
	SELECT m.org_grn, m.entity_type, m.entity_id, m.generation FROM org_marks m
	WHERE m.generation IS NOT NULL AND NOT EXISTS (SELECT 1 FROM policy_outbox o
		WHERE o.entity_type = m.entity_type AND o.entity_id = m.entity_id
			AND o.generation >= m.generation AND o.set_aside_at IS NULL)
), free AS (
	SELECT m.org_grn, m.entity_type, m.entity_id FROM org_marks m
	JOIN carried c USING (org_grn, entity_type, entity_id)
	WHERE m.generation = c.generation
	FOR UPDATE OF m SKIP LOCKED
)
UPDATE org_marks m SET generation = NULL, settled_at = clock_timestamp()
FROM free f
WHERE m.org_grn = f.org_grn AND m.entity_type = f.entity_type AND m.entity_id = f.entity_id`

// forgetSettled takes the settled rows away once no request compares with
// them (heldLasts in internal/orgfence/postgres). A row somebody holds is
// left for the next time.
const forgetSettled = `
WITH free AS (
	SELECT org_grn, entity_type, entity_id FROM org_marks
	WHERE settled_at < clock_timestamp() - interval '1 minute'
	FOR UPDATE SKIP LOCKED
)
DELETE FROM org_marks m USING free f
WHERE m.org_grn = f.org_grn AND m.entity_type = f.entity_type AND m.entity_id = f.entity_id`

// Deliver runs one delivery pass.
func (s *Store) Deliver(
	ctx context.Context, limit int, sender policyfeed.Sender,
) (policyfeed.Result, error) {
	var result policyfeed.Result
	s.tidy(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return result, errorx.Wrap(pgxerr.Classify(err, "begin pass", nil, nil), "deliver policy feed")
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	result, err = deliver(ctx, tx, limit, sender)
	if err != nil {
		return policyfeed.Result{}, errorx.Wrap(err, "deliver policy feed")
	}
	if err := tx.Commit(ctx); err != nil {
		return policyfeed.Result{}, errorx.Wrap(pgxerr.Classify(err, "commit pass", nil, nil), "deliver policy feed")
	}
	s.tell(ctx, sender)
	return result, nil
}

// readUntold reads how far each organization was carried where the policy
// service has not been told so. Numbers grow under the row of org_fences,
// so every mark up to the count this statement sees is one it sees too.
// A feed that is off says nothing: what Stop threw away was not carried.
const readUntold = `
SELECT f.org_grn, carried.number FROM org_fences f CROSS JOIN LATERAL (
	SELECT COALESCE((SELECT min(m.since) - 1 FROM org_marks m
		WHERE m.org_grn = f.org_grn AND m.generation IS NOT NULL), f.marks) AS number
) carried
WHERE f.told < f.marks AND carried.number > f.told AND (SELECT enabled FROM policy_feed)
ORDER BY f.org_grn LIMIT $1`

// noteTold keeps what the policy service was told. A row somebody holds
// is left, and its organization is told again.
const noteTold = `
WITH free AS (
	SELECT f.org_grn, d.number FROM org_fences f
	JOIN unnest($1::text[], $2::bigint[]) AS d(org_grn, number) USING (org_grn)
	WHERE f.told < d.number
	FOR UPDATE OF f SKIP LOCKED
)
UPDATE org_fences f SET told = free.number FROM free WHERE f.org_grn = free.org_grn`

// countOn has an organization count on from what the policy service was told
// of it before. Its count is behind that where this database was set back
// from a copy, and the service would take a new number for one it was told.
const countOn = `UPDATE org_fences SET marks = $2::bigint + 1 WHERE org_grn = $1 AND marks <= $2 RETURNING marks`

// numberAgain gives the marks that wait the new count, as the service has
// their own number already. since stays, so nothing is told as carried that
// was not. It runs after countOn, and sees every mark with a number below.
const numberAgain = `UPDATE org_marks SET number = $2 WHERE org_grn = $1 AND generation IS NOT NULL`

// tell tells the policy service how far each organization was carried,
// once the pass is committed: a row of org_fences that is held over a
// call would hold up whoever changes the organization. A policy service
// of before knows no number and is left alone. Any other failure is
// logged, and the next pass tells it.
func (s *Store) tell(ctx context.Context, sender policyfeed.Sender) {
	if err := s.tellCarried(ctx, sender); err != nil && !errorx.IsKind(err, errorx.KindUnimplemented) {
		slog.WarnContext(ctx, "the policy service was not told how far the organizations were carried",
			slog.String("error", err.Error()))
	}
}

func (s *Store) tellCarried(ctx context.Context, sender policyfeed.Sender) error {
	rows, err := s.pool.Query(ctx, readUntold, policyfeed.OrgsLimit)
	if err != nil {
		return pgxerr.Classify(err, "read what is not told", nil, nil)
	}
	orgs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[policyfeed.OrgCarried])
	if err != nil {
		return pgxerr.Classify(err, "read what is not told", nil, nil)
	}
	if len(orgs) == 0 {
		return nil
	}
	ahead, err := sender.SendCarried(ctx, orgs)
	if err != nil {
		return err
	}
	for _, o := range ahead {
		if err := s.countOnFrom(ctx, o); err != nil {
			return pgxerr.Classify(err, "count on from what was told", nil, nil)
		}
	}
	names, numbers := make([]string, len(orgs)), make([]int64, len(orgs))
	for i, o := range orgs {
		names[i], numbers[i] = o.Org, o.Number
	}
	_, err = s.pool.Exec(ctx, noteTold, names, numbers)
	return pgxerr.Classify(err, "note what was told", nil, nil)
}

// countOnFrom is countOn and numberAgain for one organization, so that it
// never holds one and waits for another.
func (s *Store) countOnFrom(ctx context.Context, o policyfeed.OrgCarried) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var marks int64
		switch err := tx.QueryRow(ctx, countOn, o.Org, o.Number).Scan(&marks); {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		slog.WarnContext(ctx, "the policy service was told more of an organization than this database counts: the database was set back, and counts on from there",
			slog.String("org", o.Org), slog.Int64("number", o.Number))
		_, err := tx.Exec(ctx, numberAgain, o.Org, marks)
		return err
	})
}

// tidy takes away the rows of org_marks nobody needs. Each statement is
// a transaction of its own and waits for no row. In the pass's, which
// lasts while the policy service is called, the rows would hold up
// whoever changes an organization. A failure is logged, and the next
// pass tries again.
func (s *Store) tidy(ctx context.Context) {
	for _, statement := range []string{settleCarried, forgetSettled} {
		if _, err := s.pool.Exec(ctx, statement); err != nil {
			slog.WarnContext(ctx, "the organizations' old marks are kept", slog.String("error", err.Error()))
			return
		}
	}
}

func deliver(
	ctx context.Context, tx pgx.Tx, limit int, sender policyfeed.Sender,
) (policyfeed.Result, error) {
	var result policyfeed.Result
	var enabled bool
	switch err := tx.QueryRow(ctx, holdFeed).Scan(&enabled); {
	case errors.Is(err, pgx.ErrNoRows):
		return result, nil
	case err != nil:
		return result, pgxerr.Classify(err, "hold feed", nil, nil)
	}
	if !enabled {
		return result, nil
	}

	marks, err := readMarkRows(ctx, tx, limit)
	if err != nil || len(marks) == 0 {
		return result, err
	}
	result.Marks = len(marks)
	// A restriction goes before the entities of the pass. A page the
	// service learns of before the forbid that shuts it is open to
	// whoever the organization's default role and its roles reach, for as
	// long as it takes the pass to reach the restriction, or forever
	// where the pass is cut; a forbid it learns first holds a page it does
	// not yet know, and a listing it does not yet know denies all.
	//
	// A restriction the service refuses for good is set aside before the
	// entities are sent, and the batch is read again: the page and what is
	// under it then read as pages that are not there
	// (policy_document_shut), and setting it aside marks each of them, so
	// the ones the service already holds are taken out. The page ends shut
	// to everyone. Its shares go on being delivered: one taken back or
	// lowered is taken back whatever became of the restriction, and none
	// opens a page the service does not hold. Each round sets one aside at
	// least, so the rounds end.
	for {
		refused, err := sendShuts(ctx, tx, marks, sender)
		if err != nil {
			return result, err
		}
		if len(refused) == 0 {
			break
		}
		result.DocumentSetAside = append(result.DocumentSetAside, refused...)
		if marks, err = readMarkRows(ctx, tx, limit); err != nil {
			return result, err
		}
	}
	entityMarks, linkMarks, scopedMarks, botMarks, teamMarks, docMarks := splitMarks(marks)
	entries := make([]policyfeed.Entry, len(entityMarks))
	for i, m := range entityMarks {
		entries[i] = policyfeed.Entry{Entity: m.entity, State: m.state}
	}
	refused, err := send(ctx, tx, sender, entries)
	if err != nil {
		return result, err
	}
	result.Refused = refused

	// Links go after the entities of the pass, and no sequence orders
	// them: a link is written by name, and written again by it.
	links, err := readLinks(ctx, tx, linkMarks)
	if err != nil {
		return result, err
	}
	if len(links) > 0 {
		if result.SetAside, err = sender.SendLinks(ctx, links); err != nil {
			return result, err
		}
	}
	scoped, err := readScopedLinks(ctx, tx, scopedMarks)
	if err != nil {
		return result, err
	}
	if len(scoped) > 0 {
		if result.ScopedSetAside, err = sender.SendScopedLinks(ctx, scoped); err != nil {
			return result, err
		}
	}
	bots, err := readBotLinks(ctx, tx, botMarks)
	if err != nil {
		return result, err
	}
	if len(bots) > 0 {
		if result.BotSetAside, err = sender.SendBotLinks(ctx, bots); err != nil {
			return result, err
		}
	}
	teams, err := readTeamLinks(ctx, tx, teamMarks)
	if err != nil {
		return result, err
	}
	if len(teams) > 0 {
		if result.TeamSetAside, err = sender.SendTeamLinks(ctx, teams); err != nil {
			return result, err
		}
	}
	access, err := readDocumentAccess(ctx, tx, docMarks)
	if err != nil {
		return result, err
	}
	settled := result
	settled.DocumentSetAside = nil
	if len(access) > 0 {
		if settled.DocumentSetAside, err = sender.SendDocumentAccess(ctx, access); err != nil {
			return result, err
		}
		result.DocumentSetAside = append(result.DocumentSetAside, settled.DocumentSetAside...)
	}
	return result, settleMarks(ctx, tx, marks, settled)
}

// sendShuts sends the restrictions put on among marks, and sets aside
// those the service refuses for good.
func sendShuts(ctx context.Context, tx pgx.Tx, marks []mark, sender policyfeed.Sender) ([]policyfeed.DocumentAccessRefusal, error) {
	var shuts []policyfeed.DocumentAccess
	for _, m := range marks {
		if m.class == markShuts {
			shuts = append(shuts, m.restriction)
		}
	}
	if len(shuts) == 0 {
		return nil, nil
	}
	refused, err := sender.SendDocumentAccess(ctx, shuts)
	if err != nil || len(refused) == 0 {
		return nil, err
	}
	pages := make(map[string]bool, len(refused))
	for _, r := range refused {
		pages[r.Access.Doc] = true
	}
	set := slices.DeleteFunc(slices.Clone(marks), func(m mark) bool {
		return m.class != markShuts || !pages[m.restriction.Doc]
	})
	return refused, settleMarks(ctx, tx, set, policyfeed.Result{DocumentSetAside: refused})
}

// refusal is why the service refused a link, which a mark is kept for.
type refusal struct{ code, reason string }

// settleMarks deletes the marks the pass delivered, says so of the
// organizations' own, and records the
// refusal on the mark of each link it set aside, a member's or a
// group's or a project's, a bot's, or a team's grant.
func settleMarks(
	ctx context.Context, tx pgx.Tx, marks []mark, result policyfeed.Result,
) error {
	refusals := make(map[policyfeed.Entity]refusal,
		len(result.SetAside)+len(result.ScopedSetAside)+len(result.BotSetAside)+len(result.TeamSetAside))
	for _, r := range result.SetAside {
		key := policyfeed.Entity{Type: policyfeed.RoleLinkType, ID: r.Link.Org + " " + r.Link.User}
		refusals[key] = refusal{r.Code, r.Reason}
	}
	for _, r := range result.ScopedSetAside {
		key := policyfeed.Entity{Type: policyfeed.ScopedRoleLinkType, ID: r.Link.Owner}
		refusals[key] = refusal{r.Code, r.Reason}
	}
	for _, r := range result.BotSetAside {
		key := policyfeed.Entity{Type: policyfeed.BotLinkType, ID: r.Link.Bot}
		refusals[key] = refusal{r.Code, r.Reason}
	}
	for _, r := range result.TeamSetAside {
		key := policyfeed.Entity{Type: policyfeed.TeamLinkType, ID: r.Link.Team + " " + r.Link.Resource}
		refusals[key] = refusal{r.Code, r.Reason}
	}
	for _, r := range result.DocumentSetAside {
		key := policyfeed.Entity{Type: policyfeed.DocumentAccessType}
		switch r.Access.Kind {
		case policyfeed.DocumentShare, policyfeed.DocumentPage:
			key.ID = r.Access.Kind + " " + r.Access.Doc + " " + r.Access.Principal
		case policyfeed.DocumentDefault:
			key.ID = r.Access.Kind + " " + r.Access.Org
		default:
			key.ID = r.Access.Kind + " " + r.Access.Doc
		}
		refusals[key] = refusal{r.Code, r.Reason}
	}
	var all, drop, keep markColumns
	for _, m := range marks {
		all.add(m, "", "")
		r, refused := refusals[m.entity]
		if refused {
			keep.add(m, r.code, r.reason)
		} else {
			drop.add(m, "", "")
		}
	}
	if len(keep.ids) > 0 {
		_, err := tx.Exec(ctx, setAsideMarks,
			keep.types, keep.ids, keep.generations, keep.codes, keep.reasons)
		if err != nil {
			return pgxerr.Classify(err, "set aside marks", nil, nil)
		}
	}
	if _, err := tx.Exec(ctx, dropMarks, drop.types, drop.ids, drop.generations); err != nil {
		return pgxerr.Classify(err, "delete marks", nil, nil)
	}
	_, err := tx.Exec(ctx, settleOrgMarks, all.types, all.ids, all.generations)
	return pgxerr.Classify(err, "settle the organizations' marks", nil, nil)
}

// markColumns is marks as the columns a statement unnests.
type markColumns struct {
	types, ids, codes, reasons []string
	generations                []int64
}

func (c *markColumns) add(m mark, code, reason string) {
	c.types = append(c.types, m.entity.Type)
	c.ids = append(c.ids, m.entity.ID)
	c.generations = append(c.generations, m.generation)
	c.codes = append(c.codes, code)
	c.reasons = append(c.reasons, reason)
}

func readMarkRows(ctx context.Context, tx pgx.Tx, limit int) ([]mark, error) {
	rows, err := tx.Query(ctx, readMarks, limit)
	if err != nil {
		return nil, pgxerr.Classify(err, "read marks", nil, nil)
	}
	marks, err := pgx.CollectRows(rows, scanMark)
	return marks, pgxerr.Classify(err, "read marks", nil, nil)
}

// scanMark reads one row of readMarks.
func scanMark(row pgx.CollectableRow) (mark, error) {
	var (
		m                      mark
		listed                 bool
		homeBot, homeOwner     *string
		held                   *bool
		org, members, author   *string
		owner                  *string
		types, ids, operations []string
	)
	err := row.Scan(&m.entity.Type, &m.entity.ID, &m.generation, &m.class, &listed, &homeBot, &homeOwner,
		&held, &org, &members, &types, &ids, &operations, &author, &owner)
	if err != nil {
		return m, err
	}
	switch {
	case m.class == markShuts || m.class == markLifts:
		m.restriction = policyfeed.DocumentAccess{
			Kind: policyfeed.DocumentRestrict, Doc: strings.TrimPrefix(m.entity.ID, policyfeed.DocumentRestrict+" "),
			Listed: listed, Bot: deref(homeBot), Owner: deref(homeOwner),
		}
	case held != nil:
		m.state = stateOf(org, members, author, types, ids, operations)
		if owner != nil {
			m.state.Owner = &policyfeed.Entity{Type: policyfeed.UserType, ID: *owner}
		}
	}
	return m, nil
}

// splitMarks separates the marks of the four kinds of role link and of a
// page's access but the restrictions put on from the entities'.
func splitMarks(marks []mark) (entities, links, scoped, bots, teams, documents []mark) {
	for _, m := range marks {
		if m.class == markShuts {
			continue
		}
		switch m.entity.Type {
		case policyfeed.RoleLinkType:
			links = append(links, m)
		case policyfeed.ScopedRoleLinkType:
			scoped = append(scoped, m)
		case policyfeed.BotLinkType:
			bots = append(bots, m)
		case policyfeed.TeamLinkType:
			teams = append(teams, m)
		case policyfeed.DocumentAccessType:
			documents = append(documents, m)
		default:
			entities = append(entities, m)
		}
	}
	return entities, links, scoped, bots, teams, documents
}

const (
	readDocumentShareState   = `SELECT role FROM policy_document_share_state($1)`
	readDocumentDefaultState = `SELECT role FROM policy_document_default_state($1)`
)

// readDocumentAccess reads what each marked page's access, share or
// default says, in the marks' order. No row is a page, a share or an
// organization the tables no longer hold, which names no policy.
func readDocumentAccess(ctx context.Context, tx pgx.Tx, marks []mark) ([]policyfeed.DocumentAccess, error) {
	access := make([]policyfeed.DocumentAccess, len(marks))
	for i, m := range marks {
		kind, rest, _ := strings.Cut(m.entity.ID, " ")
		a := policyfeed.DocumentAccess{Kind: kind}
		var query string
		switch kind {
		case policyfeed.DocumentShare, policyfeed.DocumentPage:
			a.Doc, a.Principal, _ = strings.Cut(rest, " ")
			if a.Principal == "" {
				return nil, errorx.New(errorx.KindInternal, "document share mark names no principal")
			}
			query = readDocumentShareState
		case policyfeed.DocumentRestrict:
			access[i] = m.restriction
			continue
		case policyfeed.DocumentDefault:
			a.Org = rest
			query = readDocumentDefaultState
		default:
			return nil, errorx.New(errorx.KindInternal, "document access mark names no kind")
		}
		err := tx.QueryRow(ctx, query, m.entity.ID).Scan(&a.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
		if err != nil {
			return nil, pgxerr.Classify(err, "read document access state", nil, nil)
		}
		access[i] = a
	}
	return access, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

const readTeamLinkState = `SELECT role FROM policy_team_link_state($1)`

// readTeamLinks reads the role each marked team holds on its resource,
// in the marks' order. No row is a grant the table no longer holds,
// and a link with no role.
func readTeamLinks(ctx context.Context, tx pgx.Tx, marks []mark) ([]policyfeed.TeamLink, error) {
	batch := &pgx.Batch{}
	links := make([]policyfeed.TeamLink, len(marks))
	for i, m := range marks {
		team, resource, ok := strings.Cut(m.entity.ID, " ")
		if !ok {
			return nil, errorx.New(errorx.KindInternal, "team link mark names no resource")
		}
		links[i] = policyfeed.TeamLink{Team: team, Resource: resource}
		batch.Queue(readTeamLinkState, m.entity.ID)
	}
	results := tx.SendBatch(ctx, batch)
	for i := range marks {
		switch err := results.QueryRow().Scan(&links[i].Role); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			_ = results.Close()
			return nil, pgxerr.Classify(err, "read team link state", nil, nil)
		}
	}
	return links, pgxerr.Classify(results.Close(), "read team link state", nil, nil)
}

const readBotLinkState = `SELECT worker, owner FROM policy_bot_link_state($1)`

// readBotLinks reads whether each marked bot is live and who registered
// it, in the marks' order. The function answers one row for any bot,
// so a bot no table holds any more reads as neither, which removes both
// its links.
func readBotLinks(ctx context.Context, tx pgx.Tx, marks []mark) ([]policyfeed.BotLink, error) {
	batch := &pgx.Batch{}
	links := make([]policyfeed.BotLink, len(marks))
	for i, m := range marks {
		links[i] = policyfeed.BotLink{Bot: m.entity.ID}
		batch.Queue(readBotLinkState, m.entity.ID)
	}
	results := tx.SendBatch(ctx, batch)
	for i := range marks {
		var owner *string
		if err := results.QueryRow().Scan(&links[i].Worker, &owner); err != nil {
			_ = results.Close()
			return nil, pgxerr.Classify(err, "read bot link state", nil, nil)
		}
		if owner != nil {
			links[i].Owner = *owner
		}
	}
	return links, pgxerr.Classify(results.Close(), "read bot link state", nil, nil)
}

const readScopedLinkState = `SELECT roles FROM policy_scoped_link_state($1)`

// readScopedLinks reads the roles each marked group or project holds,
// in the marks' order. No row is an owner the table no longer holds,
// and a link with no role.
func readScopedLinks(ctx context.Context, tx pgx.Tx, marks []mark) ([]policyfeed.ScopedLink, error) {
	batch := &pgx.Batch{}
	links := make([]policyfeed.ScopedLink, len(marks))
	for i, m := range marks {
		links[i] = policyfeed.ScopedLink{Owner: m.entity.ID}
		batch.Queue(readScopedLinkState, m.entity.ID)
	}
	results := tx.SendBatch(ctx, batch)
	for i := range marks {
		switch err := results.QueryRow().Scan(&links[i].Roles); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			_ = results.Close()
			return nil, pgxerr.Classify(err, "read scoped link state", nil, nil)
		}
	}
	return links, pgxerr.Classify(results.Close(), "read scoped link state", nil, nil)
}

const readLinkState = `SELECT role FROM policy_role_link_state($1)`

// readLinks reads the role each marked membership holds, in the marks'
// order. No row is a membership the table no longer holds, and a link
// with no role.
func readLinks(ctx context.Context, tx pgx.Tx, marks []mark) ([]policyfeed.Link, error) {
	batch := &pgx.Batch{}
	links := make([]policyfeed.Link, len(marks))
	for i, m := range marks {
		org, user, ok := strings.Cut(m.entity.ID, " ")
		if !ok {
			return nil, errorx.New(errorx.KindInternal, "role link mark names no member")
		}
		links[i] = policyfeed.Link{Org: org, User: user}
		batch.Queue(readLinkState, m.entity.ID)
	}
	results := tx.SendBatch(ctx, batch)
	for i := range marks {
		switch err := results.QueryRow().Scan(&links[i].Role); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			_ = results.Close()
			return nil, pgxerr.Classify(err, "read role link state", nil, nil)
		}
	}
	return links, pgxerr.Classify(results.Close(), "read role link state", nil, nil)
}

// readEntries reads each marked entity's state, in the marks' order.
func readEntries(ctx context.Context, tx pgx.Tx, marks []mark) ([]policyfeed.Entry, error) {
	batch := &pgx.Batch{}
	for _, m := range marks {
		batch.Queue(readState, m.entity.Type, m.entity.ID)
	}
	results := tx.SendBatch(ctx, batch)
	entries := make([]policyfeed.Entry, 0, len(marks))
	for _, m := range marks {
		state, err := scanState(results.QueryRow())
		if err != nil {
			_ = results.Close()
			return nil, pgxerr.Classify(err, "read entity state", nil, nil)
		}
		entries = append(entries, policyfeed.Entry{Entity: m.entity, State: state})
	}
	if err := pgxerr.Classify(results.Close(), "read entity state", nil, nil); err != nil {
		return nil, err
	}
	return entries, readBotOwners(ctx, tx, entries)
}

// readBotOwners states the owner of each live bot among entries.
func readBotOwners(ctx context.Context, tx pgx.Tx, entries []policyfeed.Entry) error {
	for i := range entries {
		e := &entries[i]
		if e.Entity.Type != policyfeed.BotType || e.State == nil {
			continue
		}
		var owner string
		switch err := tx.QueryRow(ctx, readBotOwner, e.Entity.ID).Scan(&owner); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "read bot owner", nil, nil)
		default:
			e.State.Owner = &policyfeed.Entity{Type: policyfeed.UserType, ID: owner}
		}
	}
	return nil
}

// scanState reads policy_entity_state's row. No row is an entity the
// owners no longer hold, and a nil state.
func scanState(row pgx.Row) (*policyfeed.State, error) {
	var (
		org, members, author *string
		types, ids           []string
		operations           []string
	)
	switch err := row.Scan(&org, &members, &types, &ids, &operations, &author); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return stateOf(org, members, author, types, ids, operations), nil
}

// stateOf is a row of policy_entity_state as a state.
func stateOf(org, members, author *string, types, ids, operations []string) *policyfeed.State {
	state := &policyfeed.State{
		Parents:    make([]policyfeed.Entity, len(types)),
		Operations: operations,
	}
	if org != nil {
		state.Org = &policyfeed.Entity{Type: "Iam::Org", ID: *org}
	}
	if members != nil {
		state.Members = &policyfeed.Entity{Type: "Iam::OrgMembers", ID: *members}
	}
	if author != nil {
		state.Author = &policyfeed.Entity{Type: policyfeed.UserType, ID: *author}
	}
	for i := range types {
		state.Parents[i] = policyfeed.Entity{Type: types[i], ID: ids[i]}
	}
	return state
}

// send delivers entries under a fresh sequence. An entity the service
// refuses is sent again as a delete under a higher one (ADR-0140 §11),
// so a bad entity denies rather than decides on what it last said. An
// organization is not: the service deletes its policies with it, and
// they do not come back with a later entry (ADR-0422).
func send(
	ctx context.Context, tx pgx.Tx, sender policyfeed.Sender, entries []policyfeed.Entry,
) ([]policyfeed.Refusal, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	sequence, err := takeSequence(ctx, tx)
	if err != nil {
		return nil, err
	}
	refused, err := sender.Send(ctx, sequence, entries)
	if err != nil || len(refused) == 0 {
		return nil, err
	}
	deletes := make([]policyfeed.Entry, 0, len(refused))
	for _, r := range refused {
		if r.Entity.Type != policyfeed.OrgType {
			deletes = append(deletes, policyfeed.Entry{Entity: r.Entity})
		}
	}
	if len(deletes) == 0 {
		return refused, nil
	}
	if sequence, err = takeSequence(ctx, tx); err != nil {
		return nil, err
	}
	again, err := sender.Send(ctx, sequence, deletes)
	if err != nil {
		return nil, err
	}
	if len(again) > 0 {
		return nil, errorx.New(errorx.KindInternal, "policy service refused an entity's delete")
	}
	return refused, nil
}

func takeSequence(ctx context.Context, tx pgx.Tx) (int64, error) {
	var sequence int64
	err := tx.QueryRow(ctx, nextSequence).Scan(&sequence)
	return sequence, pgxerr.Classify(err, "take sequence", nil, nil)
}

const linkState = `
SELECT count(*) FILTER (WHERE set_aside_at IS NULL),
       count(*) FILTER (WHERE set_aside_at IS NOT NULL)
FROM policy_outbox
WHERE entity_type = 'Iam::RoleLink'
  AND starts_with(entity_id, $1::text || ' ')
  AND ($2::text = '' OR entity_id = $1::text || ' ' || $2::text)`

// LinkState reports where the marks of a role link of org, or of the
// one of user where it is named, stand in the outbox.
func (s *Store) LinkState(ctx context.Context, org, user string) (policyfeed.LinkState, error) {
	var pending, setAside int64
	err := s.pool.QueryRow(ctx, linkState, org, user).Scan(&pending, &setAside)
	if err != nil {
		return policyfeed.LinkApplied,
			errorx.Wrap(pgxerr.Classify(err, "read link marks", nil, nil), "await role link")
	}
	switch {
	case setAside > 0:
		return policyfeed.LinkSetAside, nil
	case pending > 0:
		return policyfeed.LinkPending, nil
	}
	return policyfeed.LinkApplied, nil
}

const scopedLinkState = `
SELECT count(*) FILTER (WHERE set_aside_at IS NULL),
       count(*) FILTER (WHERE set_aside_at IS NOT NULL)
FROM policy_outbox
WHERE entity_type = 'Iam::ScopedRoleLink' AND entity_id = $1`

// ScopedLinkState reports where the mark of the scoped links of the
// group or the project owner stands in the outbox.
func (s *Store) ScopedLinkState(ctx context.Context, owner string) (policyfeed.LinkState, error) {
	var pending, setAside int64
	err := s.pool.QueryRow(ctx, scopedLinkState, owner).Scan(&pending, &setAside)
	if err != nil {
		return policyfeed.LinkApplied,
			errorx.Wrap(pgxerr.Classify(err, "read scoped link mark", nil, nil), "await scoped role link")
	}
	switch {
	case setAside > 0:
		return policyfeed.LinkSetAside, nil
	case pending > 0:
		return policyfeed.LinkPending, nil
	}
	return policyfeed.LinkApplied, nil
}

const botLinkState = `
SELECT count(*) FILTER (WHERE set_aside_at IS NULL),
       count(*) FILTER (WHERE set_aside_at IS NOT NULL)
FROM policy_outbox
WHERE entity_type = 'Iam::BotLink' AND entity_id = $1`

// BotLinkState reports where the mark of the links of the bot stands in
// the outbox.
func (s *Store) BotLinkState(ctx context.Context, bot string) (policyfeed.LinkState, error) {
	var pending, setAside int64
	err := s.pool.QueryRow(ctx, botLinkState, bot).Scan(&pending, &setAside)
	if err != nil {
		return policyfeed.LinkApplied,
			errorx.Wrap(pgxerr.Classify(err, "read bot link mark", nil, nil), "await bot link")
	}
	switch {
	case setAside > 0:
		return policyfeed.LinkSetAside, nil
	case pending > 0:
		return policyfeed.LinkPending, nil
	}
	return policyfeed.LinkApplied, nil
}

const teamLinkState = `
SELECT count(*) FILTER (WHERE set_aside_at IS NULL),
       count(*) FILTER (WHERE set_aside_at IS NOT NULL)
FROM policy_outbox
WHERE entity_type = 'Iam::TeamLink' AND entity_id = $1`

// TeamLinkState reports where the mark of a team's grant stands in the
// outbox.
func (s *Store) TeamLinkState(ctx context.Context, id string) (policyfeed.LinkState, error) {
	var pending, setAside int64
	err := s.pool.QueryRow(ctx, teamLinkState, id).Scan(&pending, &setAside)
	if err != nil {
		return policyfeed.LinkApplied,
			errorx.Wrap(pgxerr.Classify(err, "read team link mark", nil, nil), "await team grant")
	}
	switch {
	case setAside > 0:
		return policyfeed.LinkSetAside, nil
	case pending > 0:
		return policyfeed.LinkPending, nil
	}
	return policyfeed.LinkApplied, nil
}

const documentAccessState = `
SELECT count(*) FILTER (WHERE set_aside_at IS NULL),
       count(*) FILTER (WHERE set_aside_at IS NOT NULL)
FROM policy_outbox
WHERE entity_type = 'Iam::DocumentAccess' AND entity_id = $1`

// DocumentAccessState reports where the mark of a page's access stands
// in the outbox.
func (s *Store) DocumentAccessState(ctx context.Context, id string) (policyfeed.LinkState, error) {
	var pending, setAside int64
	err := s.pool.QueryRow(ctx, documentAccessState, id).Scan(&pending, &setAside)
	if err != nil {
		return policyfeed.LinkApplied,
			errorx.Wrap(pgxerr.Classify(err, "read page access mark", nil, nil), "await page access")
	}
	switch {
	case setAside > 0:
		return policyfeed.LinkSetAside, nil
	case pending > 0:
		return policyfeed.LinkPending, nil
	}
	return policyfeed.LinkApplied, nil
}

const entityPending = `
SELECT EXISTS (SELECT 1 FROM policy_outbox
	WHERE entity_type = $1 AND entity_id = $2)`

// EntityPending reports whether the outbox holds a mark of the entity.
func (s *Store) EntityPending(ctx context.Context, entity policyfeed.Entity) (bool, error) {
	var pending bool
	err := s.pool.QueryRow(ctx, entityPending, entity.Type, entity.ID).Scan(&pending)
	if err != nil {
		return false,
			errorx.Wrap(pgxerr.Classify(err, "read entity mark", nil, nil), "await entity")
	}
	return pending, nil
}

const readStanding = `
SELECT count(*) FILTER (WHERE set_aside_at IS NULL),
       count(*) FILTER (WHERE set_aside_at IS NOT NULL)
FROM policy_outbox`

// Standing counts the outbox's marks by whether a pass reads them.
func (s *Store) Standing(ctx context.Context) (policyfeed.Standing, error) {
	var standing policyfeed.Standing
	err := s.pool.QueryRow(ctx, readStanding).Scan(&standing.Pending, &standing.SetAside)
	return standing, errorx.Wrap(pgxerr.Classify(err, "read outbox", nil, nil), "read policy feed standing")
}

// Outbox counts the outbox's marks, as Store.Standing does.
func (s *Switch) Outbox(ctx context.Context) (policyfeed.Standing, error) {
	return (&Store{pool: s.pool}).Standing(ctx)
}

// Enabled reports whether the feed is on.
func (s *Switch) Enabled(ctx context.Context) (bool, error) {
	var enabled bool
	err := s.pool.QueryRow(ctx, `SELECT enabled FROM policy_feed`).Scan(&enabled)
	return enabled, errorx.Wrap(pgxerr.Classify(err, "read feed", nil, nil), "read policy feed")
}
