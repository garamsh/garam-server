package integration_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// queryCount counts the statements a pool sends.
type queryCount struct{ n atomic.Int64 }

func (c *queryCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (*queryCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// countedTasks is a task store whose statements are counted.
func countedTasks(t *testing.T) (*taskpg.Store, *queryCount) {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	counted := &queryCount{}
	cfg.ConnConfig.Tracer = counted
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	return taskpg.New(sealpg.NewKeySpace(p, spaceKeys(t)).Scoped(seal.Tasks)), counted
}

func TestTaskInboxHTTP_AsksAsManyQueriesForManyTasksAsForFew(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bob := h.user("bob")
	store, counted := countedTasks(t)
	listing := task.InboxListing{Who: bob, Max: 101, PerTask: 21}

	var rows []string
	add := func(n int) {
		for range n {
			id := h.task("ada", "Count", "bob")["id"].(string)
			h.comment("ada", id, "More.")
			// One of the reader's own, which has no row.
			h.task("bob", "Own", "bob")
		}
	}
	list := func() (int64, task.InboxPage) {
		counted.n.Store(0)
		page, err := store.Inbox(ctx, h.acme, listing)
		require.NoError(t, err)
		return counted.n.Load(), page
	}
	mark := func() int64 {
		counted.n.Store(0)
		done := true
		require.NoError(t, store.Mark(ctx, grn.GRN{}, bob, rows, task.InboxMarks{Done: &done}))
		asked := counted.n.Load()
		done = false
		require.NoError(t, store.Mark(ctx, grn.GRN{}, bob, rows, task.InboxMarks{Done: &done}))
		return asked
	}
	collect := func(page task.InboxPage) {
		rows = nil
		for _, g := range page.Groups {
			for _, r := range g.Rows {
				if len(rows) < 100 {
					rows = append(rows, r.ID)
				}
			}
		}
	}

	// The few, too, are more than a page holds, so that both lists read
	// waiting tasks beyond their page. The first read of a store also
	// fetches the space's keys, once.
	add(3)
	_, _ = list()
	listing.Max = 2
	few, page := list()
	collect(page)
	fewMark := mark()

	add(297)
	listing.Max = 101
	many, page := list()
	assert.Equal(t, 600, page.Waiting)
	require.Len(t, page.Groups, 101)
	collect(page)
	require.Len(t, rows, 100)

	assert.Equal(t, few, many)
	assert.Equal(t, fewMark, mark())
}

// corrupt changes the last byte of a sealed column of one task, so that
// it no longer opens.
func (h *coworkHTTP) corrupt(table, column, key, id string) {
	h.t.Helper()
	tag, err := h.db.Exec(context.Background(), `UPDATE `+table+` SET `+column+` = set_byte(`+column+`,
		octet_length(`+column+`) - 1, (get_byte(`+column+`, octet_length(`+column+`) - 1) + 1) % 256)
		WHERE `+key+` = $1`, id)
	require.NoError(h.t, err)
	require.NotZero(h.t, tag.RowsAffected())
}

func TestTaskInboxHTTP_WhatDoesNotOpenSpoilsItsOwnRowAlone(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	asked := func(title string) string {
		id := uuid.NewString()
		status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
			"id": id, "title": title, "assignee": h.user("bob"),
			"ask": map[string]any{"text": "Today?"},
		})
		require.Equal(t, http.StatusCreated, status, made)
		return id
	}
	move, question, text, fine := asked("Move"), asked("Question"), asked("Task"), asked("Fine")
	comment := h.comment("ada", fine, "More.")
	h.corrupt("task_moves", "said", "task_id", move)
	h.corrupt("task_questions", "said", "task_id", question)
	h.corrupt("tasks", "text", "id", text)
	h.corrupt("task_comments", "said", "id", comment)

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 5)
	by := map[string]map[string]any{}
	for _, r := range rows {
		by[r["link"].(string)] = r
	}
	// The row of a task's move: its link, or that of its question.
	of := func(id string) map[string]any {
		link := "grn:acme/iam/task/" + id
		for _, r := range rows {
			of := r["link"].(string)
			if r["of"].(map[string]any)["type"] == "move" && (of == link || strings.HasPrefix(of, link+"#")) {
				return r
			}
		}
		t.Fatalf("no row of %s in %v", id, rows)
		return nil
	}
	assert.Equal(t, "unavailable", of(move)["preview"])
	assert.NotContains(t, of(move), "title")
	assert.NotContains(t, of(move)["of"], "move")
	assert.Equal(t, "read", of(question)["preview"])
	assert.Equal(t, "unavailable", of(text)["preview"])
	assert.NotContains(t, of(text), "title")
	assert.Equal(t, "Today?", of(fine)["line"])
	unread := by["grn:acme/iam/task/"+fine+"#comment="+comment]
	require.NotNil(t, unread)
	assert.Equal(t, "unavailable", unread["preview"])
	assert.NotContains(t, unread, "line")
	assert.NotContains(t, unread, "title")
}

func TestTaskInboxHTTP_WhoLeftLearnsNothingAndMarksNothing(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	id := uuid.NewString()
	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count", "assignee": h.user("bob"), "ask": map[string]any{"text": "Today?"},
	})
	require.Equal(t, http.StatusCreated, status, made)
	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)

	// Who may not read the task is refused nothing for its question.
	h.decisions.forbid(grn.New(grn.RootOwner, user.ServiceType, "bob"), org.ActionTaskRead)
	status, body := h.markRows("bob", myInbox, map[string]any{"done": true}, rows[0])
	assert.Equal(t, http.StatusNoContent, status, body)
	clear(h.decisions.forbidden)
	status, body = h.markRows("bob", myInbox, map[string]any{"done": false}, rows[0])
	require.Equal(t, http.StatusNoContent, status, body)

	_, err := h.db.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, h.user("bob"))
	require.NoError(t, err)
	_, none := h.inbox("bob", myInbox)
	assert.Empty(t, none)
	status, body = h.markRows("bob", myInbox, map[string]any{"done": true, "read": true}, rows[0])
	assert.Equal(t, http.StatusNoContent, status, body)
	_, err = h.db.Exec(ctx, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, h.user("bob"))
	require.NoError(t, err)
	_, after := h.inbox("bob", myInbox)
	require.Len(t, after, 1)
	assert.Equal(t, false, after[0]["read"])
	assert.Equal(t, false, after[0]["done"])
}

func TestTaskInboxHTTP_SaysWhoLeftAndWhatWasTakenBack(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	id := uuid.NewString()
	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count", "assignee": h.user("bob"), "ask": map[string]any{"text": "Today?"},
	})
	require.Equal(t, http.StatusCreated, status, made)
	_, err := h.db.Exec(ctx, `UPDATE task_questions SET withdrawn_at = now() WHERE task_id = $1`, id)
	require.NoError(t, err)
	_, err = h.db.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, h.user("ada"))
	require.NoError(t, err)

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "out_of_org", rows[0]["from"].(map[string]any)["standing"])
	assert.Equal(t, true, rows[0]["outcome"].(map[string]any)["takenBack"])
	assert.NotContains(t, rows[0], "ask")
}

func TestTaskInboxHTTP_MergesOrganizations(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	other := orgRootGRN("other")
	require.NoError(t, h.orgs.AddMember(ctx, org.NewMembership(other, grn.New(grn.RootOwner, user.ServiceType, "bob"), org.RoleOwner)))
	_, err := h.db.Exec(ctx, `INSERT INTO task_moving (org_grn, moved_at) VALUES ($1, now()) ON CONFLICT DO NOTHING`, other.String())
	require.NoError(t, err)
	mine := h.task("ada", "Ours", "bob")["id"].(string)
	theirs := uuid.NewString()
	status, _, made := h.do("eve", http.MethodPost, "/v1/orgs/other/tasks", map[string]any{
		"id": theirs, "title": "Theirs", "assignee": h.user("bob"), "ask": map[string]any{"text": "Today?"},
	})
	require.Equal(t, http.StatusCreated, status, made)

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 2)
	assert.Equal(t, []any{"other", "acme"}, []any{rows[0]["org"], rows[1]["org"]}, "the newest first")

	// One open question keeps every row of the request from being marked.
	status, body := h.markRows("bob", myInbox, map[string]any{"done": true}, rows...)
	assert.Equal(t, http.StatusConflict, status, body)
	_, again := h.inbox("bob", myInbox)
	assert.Len(t, again, 2)

	first, one := h.inbox("bob", myInbox+"?pageSize=1")
	require.Len(t, one, 1)
	assert.Equal(t, "other", one[0]["org"])
	_, two := h.inbox("bob", myInbox+"?pageSize=1&pageToken="+url.QueryEscape(first["nextPageToken"].(string)))
	require.Len(t, two, 1)
	assert.Equal(t, "acme", two[0]["org"])

	_, of := h.inbox("bob", myInbox+"?link="+url.QueryEscape("grn:other/iam/task/"+theirs))
	require.Len(t, of, 1)
	assert.Equal(t, "other", of[0]["org"])
	_, of = h.inbox("bob", myInbox+"?link="+url.QueryEscape("grn:other/iam/task/"+mine))
	assert.Empty(t, of)
	_, of = h.inbox("bob", myInbox+"?link="+url.QueryEscape("https://example.com/a#b"))
	assert.Empty(t, of, "no row has an https link yet")

	_, err = h.db.Exec(ctx, `UPDATE task_moving SET moved_at = NULL WHERE org_grn = $1`, other.String())
	require.NoError(t, err)
	body, rows = h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "acme", rows[0]["org"])
	assert.NotEmpty(t, body["orgs"])
}

func TestTaskInboxHTTP_MarksAHundredRowsAtMostAndPassesOverOneDeletedMeanwhile(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	id := h.task("ada", "Count", "bob")["id"].(string)
	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)

	ids := []any{}
	for range 101 {
		ids = append(ids, uuid.NewString())
	}
	status, _, body := h.do("bob", http.MethodPost, myInbox, map[string]any{"ids": ids, "read": true})
	assert.Equal(t, http.StatusBadRequest, status, body)
	status, _, body = h.do("bob", http.MethodPost, myInbox, map[string]any{"ids": ids[:100], "read": true})
	assert.Equal(t, http.StatusNoContent, status, body)

	// The task goes while its row is being marked.
	tx, err := h.db.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `DELETE FROM tasks WHERE id = $1`, id)
	require.NoError(t, err)
	marked := make(chan int, 1)
	go func() {
		status, _ := h.markRows("bob", myInbox, map[string]any{"done": true}, rows[0])
		marked <- status
	}()
	require.Eventually(t, func() bool {
		var waiting int
		err := h.db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting > 0
	}, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))
	assert.Equal(t, http.StatusNoContent, <-marked)
}

func TestTaskInboxHTTP_AMemberMarksNoBotsRowsAndItsMarksAreCounted(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	bot := h.credentialedBot()
	h.moveTasks(true)
	status, _, made := h.do("bob", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Sweep", "assignee": bot.String(),
	})
	require.Equal(t, http.StatusCreated, status, made)
	list := "/v1/orgs/acme/bots/" + bot.Identifier + "/inbox"
	_, rows := h.inbox("bot", list)
	require.Len(t, rows, 1)

	status, body := h.markRows("bob", list, map[string]any{"read": true}, rows[0])
	assert.Equal(t, http.StatusNotFound, status, body)

	_, err := h.db.Exec(ctx, `INSERT INTO cowork_bot_writes (org_grn, bot_grn, at)
		VALUES ($1, $2, array_fill(clock_timestamp(), ARRAY[60]))`, h.acme.String(), bot.String())
	require.NoError(t, err)
	status, body = h.markRows("bot", list, map[string]any{"read": true}, rows[0])
	assert.Equal(t, http.StatusTooManyRequests, status, body)
	_, rows = h.inbox("ada", list)
	assert.Equal(t, false, rows[0]["read"])
}

func TestTaskInboxHTTP_ADelegatedTokenReachesItsBotsInboxByItsScope(t *testing.T) {
	w := newTaskAskerWorld(t, "taskinbox")
	get := func(slug string, scope ...string) int {
		t.Helper()
		key := dpoptest.NewKey(t)
		issued, err := w.issuer.IssueDelegation(context.Background(), identity.Delegation{
			Owner: w.org, Bot: w.bot, Scope: scope, ClientID: w.instance.String(), Audience: cardAudience,
			KeyThumbprint: key.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime,
		})
		require.NoError(t, err)
		path := "/v1/orgs/" + w.org.Identifier + "/bots/" + slug + "/inbox"
		r, err := http.NewRequest(http.MethodGet, w.server.URL+path, nil)
		require.NoError(t, err)
		r.Header.Set("Authorization", dpop.TokenType+" "+issued.Token)
		claims := dpoptest.Claims(r.Method, cardAudience+path, time.Now())
		claims["ath"] = dpop.TokenHash(issued.Token)
		r.Header.Set(dpop.Header, key.Sign(t, key.Header(t), claims))
		res, err := http.DefaultClient.Do(r)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		t.Log(strconv.Itoa(res.StatusCode), string(body))
		return res.StatusCode
	}
	assert.Equal(t, http.StatusOK, get(w.bot.Identifier, org.ActionTaskRead))
	assert.Equal(t, http.StatusForbidden, get(w.bot.Identifier, org.ActionTaskWrite))
	assert.Equal(t, http.StatusNotFound, get("another", org.ActionTaskRead))
}
