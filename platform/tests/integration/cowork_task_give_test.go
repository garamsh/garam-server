package integration_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// assigneeOf is a write of values that gives a task to who.
func assigneeOf(who string) map[string]json.RawMessage {
	return map[string]json.RawMessage{"assignee": json.RawMessage(`"` + who + `"`)}
}

// TestCoworkTasks_AnOriginIsHeldForWhoCouldReadIt holds which messages,
// mails and comments a task may be made from: the caller's own, on the
// page they name. Every other one is answered as one that is not there.
func TestCoworkTasks_AnOriginIsHeldForWhoCouldReadIt(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskorigin")
	bot, eve := w.bot(t).String(), grnOf("user", "taskorigin-eve").String()
	org, group := w.w.org.String(), "grn:taskorigin/iam/group/crew"
	execSQL(t, w.w.pool, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'crew', now(), now())`, group, org)
	execSQL(t, w.w.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, group, w.bob)
	insert := func(query string, args ...any) string {
		t.Helper()
		var id string
		require.NoError(t, w.w.pool.QueryRow(ctx, query+` RETURNING id::text`, args...).Scan(&id))
		return id
	}
	said := insert(`INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body) VALUES ($1, $2, $3, 'x')`, org, w.ada, w.bob)
	told := insert(`INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body) VALUES ($1, $2, $3, true, 'x')`, org, w.ada, group)
	mail := insert(`INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body) VALUES ($1, $2, 'in', 'x')`, bot, w.ada)
	letter := insert(`INSERT INTO org_mail (org_grn, sender_grn, subject, body) VALUES ($1, $2, 's', 'x')`, org, w.ada)
	execSQL(t, w.w.pool, `INSERT INTO org_mail_recipients (mail_id, user_grn, sent_at) VALUES ($1, $2, now())`, letter, w.bob)
	other := w.make(t, "Other", "", "x\n").ID
	line := insert(`INSERT INTO cowork_room_messages (room_id, sender_grn, body) VALUES ($1, $2, 'x')`, w.page.ID, w.ada)
	comment := insert(`WITH new AS (SELECT gen_random_uuid() AS id)
		INSERT INTO cowork_comments (id, node_id, thread_id, author_grn, body) SELECT id, $1, id, $2, 'x' FROM new`, w.page.ID, w.ada)

	for _, c := range []struct {
		from  cowork.Origin
		held  []string
		apart []string
	}{
		{cowork.Origin{Kind: cowork.OriginChat, ID: said}, []string{w.ada, w.bob}, []string{eve, bot}},
		{cowork.Origin{Kind: cowork.OriginChat, ID: told}, []string{w.bob}, []string{eve, w.ada}},
		{cowork.Origin{Kind: cowork.OriginMail, ID: mail}, []string{w.ada, bot}, []string{eve, w.bob}},
		{cowork.Origin{Kind: cowork.OriginOrgMail, ID: letter}, []string{w.ada, w.bob}, []string{eve, bot}},
		{cowork.Origin{Kind: cowork.OriginRoom, Page: w.page.ID, ID: line}, []string{w.ada}, nil},
		{cowork.Origin{Kind: cowork.OriginComment, Page: w.page.ID, ID: comment}, []string{w.ada}, nil},
	} {
		has := func(who string, o cowork.Origin) bool {
			t.Helper()
			ok, err := w.store.HoldsOrigin(ctx, w.w.org, who, o)
			require.NoError(t, err)
			return ok
		}
		for _, who := range c.held {
			assert.True(t, has(who, c.from), "%s for %s", c.from, who)
			none := c.from
			none.ID = uuid.NewString()
			assert.False(t, has(who, none), "one that is not there: %s", none)
			none.ID = "said"
			assert.False(t, has(who, none), "a name that is no ID: %s", none)
			elsewhere, err := w.store.HoldsOrigin(ctx, grnOf("org", "elsewhere"), who, c.from)
			require.NoError(t, err)
			assert.Equal(t, c.from.Page != "", elsewhere, "of another organization: %s", c.from)
		}
		for _, who := range c.apart {
			assert.False(t, has(who, c.from), "%s for %s", c.from, who)
		}
		if c.from.Page != "" {
			moved := c.from
			moved.Page = other
			assert.False(t, has(w.ada, moved), "on another page: %s", moved)
		}
	}
	// A deleted first comment stands empty over its replies.
	execSQL(t, w.w.pool, `UPDATE cowork_comments SET deleted = true, body = '' WHERE id = $1`, comment)
	gone, err := w.store.HoldsOrigin(ctx, w.w.org, w.ada, cowork.Origin{Kind: cowork.OriginComment, Page: w.page.ID, ID: comment})
	require.NoError(t, err)
	assert.False(t, gone, "a deleted comment")
}

// TestCoworkTasks_EveryWriteThatGivesATaskSharesItsPageAlone holds the
// share of garam ADR-0377 in the writes that name an assignee and are no
// move: made with the write, and refused with it.
func TestCoworkTasks_EveryWriteThatGivesATaskSharesItsPageAlone(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskgiven")
	with := func(reach string) document.Given {
		return document.Given{Shares: []document.ShareDraft{{Recipient: w.bob, Role: document.RoleEdit}}, Reach: reach}
	}
	alone := func(id string) int {
		return countRows(t, w.w.pool, `SELECT count(*) FROM cowork_shares WHERE node_id = '`+id+`' AND page_only AND role = 'edit' AND recipient_grn = '`+w.bob+`'`)
	}
	pages := func() int { return countRows(t, w.w.pool, `SELECT count(*) FROM cowork_nodes`) }

	page := w.make(t, "Ship", w.page.ID, "x\n")
	_, err := w.store.AssignPage(ctx, w.w.org, w.ada, page.ID, page.Version, assigneeOf(w.bob), with("before"))
	require.ErrorIs(t, err, document.ErrGrant)
	assert.Zero(t, alone(page.ID))
	assert.Equal(t, page.Version, w.read(t, page.ID).Version, "a write refused leaves the values")
	_, err = w.store.AssignPage(ctx, w.w.org, w.ada, page.ID, page.Version, assigneeOf(w.bob), with(w.reach(page.ID)))
	require.NoError(t, err)
	assert.Equal(t, 1, alone(page.ID))
	assert.Equal(t, w.bob, w.task(page.ID).Task.Assignee)

	draft := document.NodeDraft{
		Title: "Under", Kind: document.NodePage, Parent: w.page.ID, Given: with("before"),
		Properties: document.Properties(assigneeOf(w.bob)),
	}
	held := pages()
	_, err = w.store.CreateNode(ctx, w.w.org, w.ada, draft)
	require.ErrorIs(t, err, document.ErrGrant)
	assert.Equal(t, held, pages())
	draft.Given = with(w.reach(w.page.ID))
	made, err := w.store.CreateNode(ctx, w.w.org, w.ada, draft)
	require.NoError(t, err)
	assert.Equal(t, 1, alone(made.ID))
	assert.Zero(t, alone(w.page.ID), "nothing above it is shared")

	old := w.make(t, "Old", w.page.ID, "x\n")
	change := document.LegacyChange{Patch: assigneeOf(w.bob), Version: old.Version, Given: with("before")}
	_, err = w.store.ChangeLegacy(ctx, w.w.org, w.ada, old.ID, change)
	require.ErrorIs(t, err, document.ErrGrant)
	change.Given = with(w.reach(old.ID))
	_, err = w.store.ChangeLegacy(ctx, w.w.org, w.ada, old.ID, change)
	require.NoError(t, err)
	assert.Equal(t, 1, alone(old.ID))
}

// TestCoworkTasks_AWriteThatSharesTakesThePagesLockBeforeARow holds the
// order of cowork_access_race_test.go in the writes that give a task:
// while another holds the lock on the pages, each waits with no row of
// the page or of the policy feed taken.
func TestCoworkTasks_AWriteThatSharesTakesThePagesLockBeforeARow(t *testing.T) {
	for name, write := range map[string]func(w taskWorld, id string, given document.Given) error{
		"made": func(w taskWorld, id string, given document.Given) error {
			_, err := w.store.MakeTask(context.Background(), w.w.org, w.ada, document.TaskDraft{
				Page: document.NodeDraft{Title: "New", Parent: id, Given: given}, Assignee: w.bob, RequestedBy: w.ada,
			})
			return err
		},
		"moved": func(w taskWorld, id string, given document.Given) error {
			return w.step(w.ada, id, document.TaskStep{Move: cowork.MoveAssign, To: w.bob, Given: given})
		},
		"set": func(w taskWorld, id string, given document.Given) error {
			_, err := w.store.AssignPage(context.Background(), w.w.org, w.ada, id, 0, assigneeOf(w.bob), given)
			return err
		},
		"a page made": func(w taskWorld, id string, given document.Given) error {
			_, err := w.store.CreateNode(context.Background(), w.w.org, w.ada, document.NodeDraft{
				Title: "New", Kind: document.NodePage, Parent: id, Given: given, Properties: document.Properties(assigneeOf(w.bob)),
			})
			return err
		},
		"a page changed": func(w taskWorld, id string, given document.Given) error {
			_, err := w.store.ChangeLegacy(context.Background(), w.w.org, w.ada, id, document.LegacyChange{
				Patch: assigneeOf(w.bob), Version: 1, Given: given,
			})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			w := newTaskWorld(t, "tasklock")
			id := w.give(w.ada, w.ada, nil)
			given := document.Given{Shares: []document.ShareDraft{{Recipient: w.bob, Role: document.RoleEdit}}, Reach: w.reach(id)}
			held, err := w.w.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = held.Rollback(ctx) }()
			_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.w.org.String())
			require.NoError(t, err)
			done := make(chan error, 1)
			go func() { done <- write(w, id, given) }()
			(&accessFeed{t: t, pool: w.w.pool}).waiting(held)
			_, err = held.Exec(ctx, `SELECT 1 FROM cowork_nodes WHERE id = $1 FOR UPDATE NOWAIT`, id)
			require.NoError(t, err, "the page is not held")
			_, err = held.Exec(ctx, `SELECT policy_outbox_mark('Iam::User', $1::text)`, w.bob)
			require.NoError(t, err)
			require.NoError(t, held.Commit(ctx))
			require.NoError(t, <-done)
		})
	}
}

// TestCoworkTasks_WhoManagesAPageWritesNoneOfTheServersValues holds
// garam ADR-0377 decision 7 against the store, in the four writes that
// name a value or a property, by the one who alone manages the page.
func TestCoworkTasks_WhoManagesAPageWritesNoneOfTheServersValues(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskvalues")
	id, listed := w.give(w.ada, w.bob, nil), true
	_, err := w.store.SetShares(ctx, w.w.org, w.ada, id, []document.ShareDraft{{Recipient: w.ada, Role: document.RoleManage}}, &listed)
	require.NoError(t, err)
	sheet := func(as string) cowork.Sheet {
		return cowork.Sheet{Properties: []cowork.Definition{{ID: cowork.PropertyID(as), Name: "Mine", Kind: cowork.KindText}}}
	}
	before := w.read(t, id)
	for _, value := range []string{"next", "requested_by", "origin"} {
		patch := map[string]json.RawMessage{value: json.RawMessage(`"` + w.ada + `"`)}
		_, err = w.store.CreateNode(ctx, w.w.org, w.ada, document.NodeDraft{Title: "x", Kind: document.NodePage, Parent: id, Properties: document.Properties(patch)})
		require.ErrorIs(t, err, document.ErrServerProperty, "a page made with %s", value)
		_, err = w.store.SetProperties(ctx, w.w.org, w.ada, id, 0, patch)
		require.ErrorIs(t, err, document.ErrServerProperty, "%s set", value)
		_, err = w.store.ChangeSheet(ctx, w.w.org, w.ada, id, sheet(value), before.Version, nil)
		require.ErrorIs(t, err, document.ErrServerProperty, "a sheet with %s", value)
		_, err = w.store.ChangeLegacy(ctx, w.w.org, w.ada, id, document.LegacyChange{Patch: patch, Version: before.Version})
		require.ErrorIs(t, err, document.ErrServerProperty, "%s in a change of the page", value)
	}
	assert.Equal(t, before.Properties, w.read(t, id).Properties)
	assert.Equal(t, before.Version, w.read(t, id).Version)
	_, err = w.store.ChangeSheet(ctx, w.w.org, w.ada, id, sheet("mine"), before.Version, nil)
	require.NoError(t, err, "control: a property of its own")
}
