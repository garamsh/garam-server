package integration_test

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

// sealedInPlace are the columns of 000185 and later that hold
// their sealed values themselves (ADR-0379 decision 3).
var sealedInPlace = []string{
	"cowork_changes.note", "cowork_changes.was", "cowork_comments.place", "cowork_live_checkpoints.state", "cowork_node_versions.name",
	"cowork_task_moves.said", "cowork_questions.said", "cowork_answers.said",
	"cowork_errand_questions.said", "cowork_errand_answers.said",
	"cowork_blobs.file_key", "cowork_blobs.name", "cowork_blobs.media_type",
	"org_skill_versions.name", "org_skill_versions.summary", "org_skill_versions.body",
	"cowork_draft_keys.draft_key",
	"tasks.head", "tasks.text", "task_moves.said", "task_questions.said", "task_answers.said", "task_comments.said",
	"task_errand_questions.said", "task_errand_answers.said",
}

// messageTables are the tables of what people and bots write to one
// another.
var messageTables = []string{"org_messages", "org_chat_settings", "messages", "registered_bot_mail", "bot_seat_mail", "team_mail", "org_mail"}

// wordTables are the tables of what bots are told and of an order's
// messages (ADR-0479 decision 14).
var wordTables = []string{"registered_bots", "bot_seat_terms", "bot_declarations", "bot_declaration_changes", "store_orders", "store_order_messages", "product_items"}

// readableColumns are the columns of the sealed tables that stay
// readable, none of them what a person wrote: who, which, of what kind,
// in what order, and the wrapped keys. A participant's name is no page's
// text and is kept readable where they are: cowork_errands.bot_name is
// the personal bot's as its record had it when it was picked, and
// bot_look is the names of the parts it was drawn with.
var readableColumns = []string{
	// A task's errand is kept as Cowork's is.
	"task_errand_answers.org_grn",
	"cowork_task_page_changes.org_grn", "task_held.org_grn", "task_move_unopened.org_grn",
	"task_move_forbidden.org_grn",
	// The names of rules, which the policy service keeps readable.
	"task_move_forbidden.rules",
	"task_errand_events.bot_grn", "task_errand_events.let_readers", "task_errand_events.org_grn", "task_errand_events.owner_grn",
	"task_errand_events.state", "task_errand_events.why",
	"task_errand_questions.org_grn", "task_errand_questions.owner_grn",
	"task_errands.bot_grn", "task_errands.bot_look", "task_errands.bot_name", "task_errands.org_grn", "task_errands.over_why",
	"task_errands.owner_grn", "task_errands.run_key", "task_errands.state", "task_errands.stopped_why",
	"cowork_answers.by_grn",
	"cowork_blob_pieces.org_grn", "cowork_blob_pieces.state",
	"cowork_blobs.org_grn", "cowork_blobs.started_by", "cowork_blobs.state",
	"cowork_block_marks.block", "cowork_block_marks.bot_grn",
	"cowork_bot_writes.bot_grn", "cowork_bot_writes.org_grn",
	"cowork_changes.by_grn", "cowork_changes.cause", "cowork_changes.cause_principal",
	"cowork_comments.author_grn", "cowork_comments.resolved_by",
	"cowork_copies.editor_grn", "cowork_copies.owner_grn", "cowork_copies.source",
	"cowork_draft_keys.org_grn", "cowork_draft_keys.user_grn",
	"cowork_errand_events.bot_grn", "cowork_errand_events.let_readers", "cowork_errand_events.org_grn", "cowork_errand_events.owner_grn",
	"cowork_errand_events.state", "cowork_errand_events.why",
	// An event holds a link and no word.
	"cowork_events.kind", "cowork_events.link", "cowork_events.locator", "cowork_events.org_grn", "cowork_events.reader_grn",
	"cowork_errand_pages.org_grn", "cowork_errand_pages.owner_grn", "cowork_errand_pages.readers", "cowork_errand_questions.owner_grn",
	"cowork_errand_reads.org_grn", "cowork_errand_reads.bot_grn", "cowork_errands.bot_grn", "cowork_errands.bot_look", "cowork_errands.bot_name", "cowork_errands.org_grn", "cowork_errands.over_why",
	"cowork_errands.owner_grn", "cowork_errands.state",
	"cowork_live_updates.editor_grn",
	"cowork_meetings.note_taker", "cowork_meetings.started_by",
	// The key is the thumbprint of a public one.
	"cowork_errands.run_key", "cowork_errands.stopped_why",
	"cowork_node_versions.editor_grn", "cowork_node_versions.kind",
	"cowork_nodes.author_grn", "cowork_nodes.editor_grn", "cowork_nodes.kind", "cowork_nodes.org_grn",
	"cowork_nodes.position", "cowork_nodes.reserved",
	"cowork_notices.bot_grn", "cowork_notices.by_grn", "cowork_notices.kind", "cowork_notices.user_grn",
	"cowork_object_deletions.org_grn",
	"cowork_page_bytes.org_grn", "cowork_pins.org_grn",
	"cowork_publications.org_grn", "cowork_publications.published_by", "cowork_publications.token",
	"cowork_questions.by_grn",
	"cowork_room_members.member_grn", "cowork_room_messages.sender_grn",
	"cowork_runs.bot", "cowork_runs.outcome",
	"cowork_shares.recipient_grn", "cowork_shares.role", "cowork_shares.shared_by",
	"cowork_space_keys.org_grn", "cowork_space_keys.owner_grn", "cowork_space_keys.user_grn", "cowork_space_keys.wrapped",
	"messages.author", "messages.claim_id", "messages.claim_holder", "messages.id", "messages.idempotency_key",
	"messages.recipient_grn", "messages.sender_grn", "messages.traceparent",
	"org_chat_settings.conversation", "org_chat_settings.org_grn", "org_chat_settings.owner_grn",
	"org_messages.org_grn", "org_messages.recipient_grn", "org_messages.sender_grn", "org_messages.request_id",
	// Why a bot could not answer, a code of at most 32 letters and digits
	// on the way in and out.
	"org_messages.failure",
	"bot_seat_mail.id", "bot_seat_mail.from_bot_grn", "bot_seat_mail.person_grn", "bot_seat_mail.seat_grn",
	"registered_bot_mail.id", "registered_bot_mail.bot_grn", "registered_bot_mail.direction", "registered_bot_mail.from_bot_grn",
	"registered_bot_mail.in_reply_to", "registered_bot_mail.person_grn",
	"org_mail.org_grn", "org_mail.sender_grn",
	// A team's name is on its page of the organization for every member.
	"team_mail.id", "team_mail.org_grn", "team_mail.team_grn", "team_mail.team_name", "team_mail.direction", "team_mail.writer_grn",
	"team_mail.for_grn", "team_mail.holder_grn", "team_mail.in_reply_to", "team_mail.received", "team_mail.via_grn", "team_mail.via_contact",
	"cowork_task_laters.user_grn", "cowork_task_moves.by_grn", "cowork_task_people.who_grn",
	"org_skill_versions.applied_by", "org_skill_versions.org_grn",
	// Where a public skill's version came from, which is published.
	"org_skill_versions.source_skill", "org_skill_versions.source_sha256",
	"org_skill_versions.source_author", "org_skill_versions.source_repository",
	"org_skill_versions.source_commit", "org_skill_versions.source_license",
	"org_skill_versions.source_license_text",
	"org_skill_acceptances.accepted_by", "org_skill_acceptances.bot_grn",
	"org_skills.changed_by", "org_skills.org_grn", "org_skills.teams", "org_skills.bots",
	"tasks.org_grn",
	"task_people.org_grn", "task_people.who_grn",
	// What is linked, which is asked from its side (ADR-0467 decision 6).
	"task_links.org_grn", "task_links.service", "task_links.target", "task_links.locator",
	"task_moves.org_grn", "task_moves.by_grn",
	"task_questions.org_grn", "task_questions.by_grn",
	"task_answers.org_grn", "task_answers.by_grn",
	"task_comments.org_grn", "task_comments.by_grn",
	"task_changes.org_grn", "task_changes.by_grn", "task_changes.via", "task_changes.parts",
	// Who asked, and who confirmed (garam ADR-0481 decision 8).
	"task_changes.asked_for", "task_comments.asked_for", "tasks.confirmed_by",
	"task_moving.org_grn", "task_gone.org_grn", "task_gone_comments.org_grn",
	// A bot's name and its job are on the organization's list of bots.
	"registered_bots.company", "registered_bots.engine", "registered_bots.grn", "registered_bots.isolation", "registered_bots.job",
	"registered_bots.look", "registered_bots.model", "registered_bots.name", "registered_bots.org_grn", "registered_bots.owner_grn",
	"registered_bots.seat_grn", "registered_bots.state",
	"bot_seat_terms.job", "bot_seat_terms.name", "bot_seat_terms.sealed_for", "bot_seat_terms.seat_grn", "bot_seat_terms.written_by",
	"bot_declarations.id", "bot_declarations.instance_grn", "bot_declarations.kind", "bot_declarations.name", "bot_declarations.namespace",
	"bot_declarations.traceparent",
	"bot_declaration_changes.declaration_id", "bot_declaration_changes.instance_grn", "bot_declaration_changes.op",
	"bot_declaration_changes.traceparent",
	// The title of an order and of an item is a name (ADR-0480).
	"store_order_messages.author_grn", "store_order_messages.kind", "store_order_messages.side",
	"store_orders.deleted_maker", "store_orders.for_grn", "store_orders.for_kind", "store_orders.maker_org_grn", "store_orders.placed_by_grn",
	"store_orders.product_name", "store_orders.state", "store_orders.title", "product_items.state", "product_items.title",
}

// TestCoworkSealing_EveryColumnThatCanHoldTextIsSealedOrNamedReadable
// reads the schema. A column of a sealed table that can hold text is
// sealed, beside itself or in place, or is named above as readable, so
// a column a migration adds fails here until somebody says which. Each
// sealed one is filled by the world the other tests search, and is
// written back by the unsealing.
func TestCoworkSealing_EveryColumnThatCanHoldTextIsSealedOrNamedReadable(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealcolumns")
	rows, err := w.pool.Query(ctx, `SELECT table_name || '.' || column_name FROM information_schema.columns
			JOIN information_schema.tables USING (table_schema, table_name)
		WHERE table_type = 'BASE TABLE' AND table_schema = 'public' AND (table_name LIKE 'cowork\_%' OR table_name LIKE 'org\_skill%'
		    OR table_name = 'tasks' OR table_name LIKE 'task\_%' OR table_name = ANY($1))
		  AND ltrim(udt_name, '_') NOT IN ('uuid', 'timestamptz', 'int2', 'int4', 'int8', 'bool')`, slices.Concat(messageTables, wordTables))
	require.NoError(t, err)
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)

	filled := func(column string) int {
		table, name, _ := strings.Cut(column, ".")
		return countRows(t, w.pool, `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()+` WHERE `+pgx.Identifier{name}.Sanitize()+` IS NOT NULL`)
	}
	var beside, tables []string
	for _, c := range columns {
		table, _, _ := strings.Cut(c, ".")
		switch {
		case strings.HasSuffix(c, "_sealed"):
			beside = append(beside, c)
		case slices.Contains(sealedInPlace, c):
		case slices.Contains(columns, c+"_sealed"):
			tables = append(tables, table)
			continue
		default:
			assert.Contains(t, readableColumns, c, "%s can hold text and is neither sealed nor named readable", c)
			continue
		}
		tables = append(tables, table)
		assert.Contains(t, sealedTables, table)
		assert.Positive(t, filled(c), "the world fills %s", c)
	}
	assert.Subset(t, columns, append(slices.Clone(readableColumns), sealedInPlace...), "each column named is there")
	assert.Subset(t, tables, sealedTables)
	require.NoError(t, w.store.Unseal(ctx))
	for _, c := range beside {
		assert.Zero(t, filled(c), "%s is written back", c)
	}
}

// TestCoworkSealing_GoesOverEveryTableWithASealedColumn reads the schema,
// so that a table given a sealed column is not left out of the sealing,
// the unsealing and the check without a word.
func TestCoworkSealing_GoesOverEveryTableWithASealedColumn(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	// A column sealed in place has its key's version beside it.
	rows, err := p.Query(ctx, `SELECT DISTINCT table_name::text FROM information_schema.columns
			JOIN information_schema.tables USING (table_schema, table_name)
		WHERE table_type = 'BASE TABLE' AND table_schema = 'public'
		  AND (column_name LIKE '%\_sealed' OR column_name = 'key_version')`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	require.NotEmpty(t, tables)
	states, err := documentpg.New(p, yjsEngine(t), spaceKeys(t)).Check(ctx)
	require.NoError(t, err)
	var over []string
	for _, state := range states {
		over = append(over, state.Table)
	}
	assert.Subset(t, over, tables)
}

// TestCoworkSealing_AValueKeptOutOfSightIsSealed follows a value whose
// property went from the sheet above by an editor who may not write its
// page: it is kept through a revert, the trash and back, sealed at each
// step, and is shown again once the property is.
func TestCoworkSealing_AValueKeptOutOfSightIsSealed(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "sealhidden")
	ada := w.owner.String()
	value := func() string {
		assert.Empty(t, found(t, w.pool, secret))
		for _, table := range []string{"cowork_nodes", "cowork_node_versions", "cowork_changes"} {
			assert.Zero(t, underVersion(t, w.pool, table, 0), table)
		}
		n, err := w.store.Node(ctx, w.org, w.child)
		require.NoError(t, err)
		return string(n.Properties["area"])
	}
	kept := value()
	require.Contains(t, kept, secret)
	top, err := w.store.Node(ctx, w.org, w.page)
	require.NoError(t, err)
	require.NotNil(t, top.Sheet)
	sheet := *top.Sheet

	bare := cowork.NewSheet()
	asked, err := w.store.Unfitted(ctx, w.org, w.page, func(*cowork.Sheet) cowork.Sheet { return bare })
	require.NoError(t, err)
	assert.Contains(t, asked, w.child, "the values under it are read sealed")
	top, err = w.store.ChangeSheet(ctx, w.org, ada, w.page, bare, top.Version, nil)
	require.NoError(t, err)
	require.Equal(t, kept, value(), "nobody said the editor may write the page")
	above, err := w.store.ParentSheets(ctx, w.org, []string{w.page})
	require.NoError(t, err)
	require.NotNil(t, above[w.page])
	assert.Empty(t, above[w.page].Properties)

	title := secret + " child again"
	child, err := w.store.Node(ctx, w.org, w.child)
	require.NoError(t, err)
	_, err = w.store.ChangeNode(ctx, w.org, ada, w.child, document.NodeChange{Title: &title, Version: child.Version})
	require.NoError(t, err)
	_, err = liveWorld{w: w.registrationWorld, store: w.store}.revert(t, ada, w.child, document.Revert{Version: 1, Note: secret})
	require.NoError(t, err)
	require.Equal(t, kept, value(), "a revert keeps it")
	_, err = w.store.TrashNode(ctx, w.org, ada, w.child, nil)
	require.NoError(t, err)
	_, err = w.store.RestoreNode(ctx, w.org, ada, w.child, document.NodeRestore{})
	require.NoError(t, err)
	require.Equal(t, kept, value(), "and so does the trash")

	_, err = w.store.ChangeSheet(ctx, w.org, ada, w.page, sheet, top.Version, nil)
	require.NoError(t, err)
	child, err = w.store.Node(ctx, w.org, w.child)
	require.NoError(t, err)
	assert.Equal(t, kept, string(document.Shown(&sheet, nil, child.Properties)["area"]))
	require.Equal(t, kept, value())
}

// TestCoworkSealing_WaitsForNoRowAnotherTransactionHolds holds an
// organization's lock and one of its pages, as a move does. A rotation
// and a pass end without them and leave that page, and so does an
// unsealing, with an error; none waits with rows in hand.
func TestCoworkSealing_WaitsForNoRowAnotherTransactionHolds(t *testing.T) {
	w := newSealedWorld(t, "sealheld")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, w.org.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM cowork_nodes WHERE id = $1 FOR NO KEY UPDATE`, w.page)
	require.NoError(t, err)
	pages := func(version int) int {
		return countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1 AND key_version = $2`, w.org.String(), version)
	}

	keys, err := w.store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := w.store.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, w.store.Seal(ctx))
	assert.Equal(t, 1, pages(1), "the page held is left")
	assert.Positive(t, pages(2))
	err = w.store.Unseal(ctx)
	assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "%v", err)
	assert.Equal(t, 1, pages(1))
	assert.Zero(t, pages(2))

	require.NoError(t, tx.Rollback(ctx))
	require.NoError(t, w.store.Unseal(ctx))
	assert.Zero(t, pages(1), "let go, it is written back")
}

// TestCoworkSealing_MeetsNoDeadlockWithWhatIsDoneToATree rotates,
// seals and unseals while the tree's pages are moved, trashed, restored
// and written.
func TestCoworkSealing_MeetsNoDeadlockWithWhatIsDoneToATree(t *testing.T) {
	ctx := context.Background()
	l, seen := newLockWorld(t, "seallocks")
	ada, root := l.w.owner.String(), l.page.ID
	tops := []string{l.make(t, "Left", root, "one\n").ID, l.make(t, "Right", root, "one\n").ID}
	var pages []string
	for range 12 {
		pages = append(pages, l.make(t, "Page", tops[0], "one\n").ID)
	}
	stop, done := make(chan struct{}), sync.WaitGroup{}
	again := func(do func(id string) error) {
		done.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := do(pages[rand.IntN(len(pages))]); err != nil && errorx.KindOf(err) == errorx.KindInternal {
					t.Errorf("a write beside the sealing: %v", err)
				}
			}
		})
	}
	again(func(id string) error {
		_, err := l.store.MoveNode(ctx, l.w.org, ada, id, document.NodeMove{Parent: tops[rand.IntN(2)]})
		return err
	})
	again(func(id string) error {
		_, err := l.store.SetProperties(ctx, l.w.org, ada, id, 0, map[string]json.RawMessage{"status": json.RawMessage(`"todo"`)})
		return err
	})
	again(func(string) error {
		if _, err := l.store.TrashNode(ctx, l.w.org, ada, tops[1], nil); err != nil {
			return err
		}
		_, err := l.store.RestoreNode(ctx, l.w.org, ada, tops[1], document.NodeRestore{})
		return err
	})
	for range 8 {
		keys, err := l.store.SpaceKeys(ctx)
		require.NoError(t, err)
		_, err = l.store.Rotate(ctx, keys[0])
		require.NoError(t, err)
		require.NoError(t, l.store.Seal(ctx))
	}
	// What is written meanwhile is sealed, so the unsealing may not end.
	if err := l.store.Unseal(ctx); err != nil {
		assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "%v", err)
	}
	close(stop)
	done.Wait()
	assert.Zero(t, seen.seen.Load(), "no statement was ended for a deadlock")
	require.NoError(t, l.store.Unseal(ctx))
	require.NoError(t, l.store.Seal(ctx))
}
