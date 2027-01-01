//go:build policyservice

package integration_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// editedBy lists the page to ada and those who may edit it, which an
// errand of theirs takes.
func (r taskRun) editedBy(page string, who ...string) {
	r.t.Helper()
	shares := []map[string]any{{"recipient": r.user("ada").String(), "role": "manage"}}
	for _, name := range who {
		shares = append(shares, map[string]any{"recipient": r.user(name).String(), "role": "edit"})
	}
	status, out := r.share(page, map[string]any{"shares": shares, "listedOnly": true})
	require.Equal(r.t, http.StatusOK, status, out)
}

// ownersAlone are the parts of a question only its owner is told, in
// their own session.
var ownersAlone = []string{"skill", "length", "pages", "task", "readers", "presses"}

// TestTaskErrandOwner_WhatAQuestionIsAboutIsItsOwnersAlone holds
// garam-server ADR-0467 decision 16: a run's caller is its owner's
// name and is told no more than another reader of the task.
func TestTaskErrandOwner_WhatAQuestionIsAboutIsItsOwnersAlone(t *testing.T) {
	told := func(t *testing.T, r taskRun, owners ...string) {
		t.Helper()
		q := r.asked("bob")
		for _, field := range owners {
			assert.Contains(t, q, field, "control")
		}
		// The errand waits for its owner, so its run reads no more: one
		// taken anew does.
		status, out := r.as("ada", http.MethodGet, r.of(r.task), nil)
		require.Equal(t, http.StatusOK, status, out)
		for _, field := range ownersAlone {
			assert.NotContains(t, r.asked("ada"), field, "another in the task")
		}
		status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
		require.Equal(t, http.StatusOK, status, out)
		r.again()
		status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
		require.Equal(t, http.StatusOK, status, out)
		asked := out["errand"].(map[string]any)["question"].(map[string]any)
		for _, field := range ownersAlone {
			assert.NotContains(t, asked, field, "its run")
		}
	}
	t.Run("of a copy", func(t *testing.T) {
		r := newTaskReader(t, map[string]any{"outside": false})
		status, out := r.asksOwner("/ask", map[string]any{"kind": "copy", "skill": "review", "length": 40})
		require.Equal(t, http.StatusNoContent, status, out)
		told(t, r, "skill", "length")
	})
	t.Run("of readers", func(t *testing.T) {
		r, _, _ := refusedForReaders(t)
		told(t, r, "pages", "readers")
	})
}

// A task that was a page keeps its ID. What is let of the task's words
// is not let of the page.
func TestTaskErrandOwner_TheTasksWordsAreLetApartFromThePageOfItsID(t *testing.T) {
	w := newAccessWorld(t)
	status, out := w.as("ada", http.MethodPost, pages, map[string]any{"title": "Was a task"})
	require.Equal(t, http.StatusCreated, status, out)
	was := out["id"].(string)
	w.db = w.pool
	w.moveTasks(true)
	// The move makes the task in the store: the API takes no page's ID.
	_, err := w.tasks.Make(context.Background(), orgRootGRN("acme"), task.Actor{ID: w.user("ada").String()},
		task.Draft{ID: was, Title: "Was a task", Assignee: w.user("bob").String()})
	require.NoError(t, err)
	status, out = w.as("ada", http.MethodGet, orgTasks+"/"+was, nil)
	require.Equal(t, http.StatusOK, status, out)
	r := reading(t, newTaskRunOf(t, w, out, map[string]any{"outside": false}))
	open := r.topPage("Plan")
	r.links(open, was)

	status, out = r.notes(open)
	require.Equal(t, http.StatusConflict, status, out)
	q := r.asked("bob")
	assert.Equal(t, true, q["task"])
	assert.NotContains(t, q, "pages")
	status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	r.again()
	status, out = r.notes(open)
	require.Equal(t, http.StatusCreated, status, "control: the task's words are let: %v", out)

	r.editedBy(was, "bob")
	status, out = r.asRun(http.MethodGet, pages+"/"+was, nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.notes(open)
	require.Equal(t, http.StatusConflict, status, out)
	q = r.asked("bob")
	assert.NotContains(t, q, "task", "the task's words were let already")
	assert.Equal(t, []any{map[string]any{"id": was, "title": "Was a task"}}, q["pages"])
}

// A reader the owner is told of is named, though they are not in the
// task, and what the owner pressed is recorded as it was asked.
func TestTaskErrandOwner_ReadersOutsideTheTaskAreNamed(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.editedBy(page, "bob", "dee")
	narrow := r.topPage("Narrow")
	r.editedBy(narrow, "bob")
	r.links(page, narrow)
	status, out := r.asRun(http.MethodGet, pages+"/"+narrow, nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.notes(page)
	require.Equal(t, http.StatusConflict, status, out)
	q := r.asked("bob")
	readers := q["readers"].([]any)
	require.Len(t, readers, 1)
	assert.Equal(t, r.user("dee").String(), readers[0].(map[string]any)["id"])
	assert.NotEmpty(t, readers[0].(map[string]any)["name"])
	status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, 2, countRows(t, r.pool,
		`SELECT count(*) FROM task_errand_events WHERE errand_id = $1 AND let_page IS NOT NULL AND NOT let_opens`, r.errand))
}

// A page the bot is let read is recorded as one opened to it.
func TestTaskErrandOwner_ALetToReadIsRecordedAsOne(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	q := r.askedToRead(page)
	status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, 1, countRows(t, r.pool,
		`SELECT count(*) FROM task_errand_events WHERE let_page = $1 AND let_opens`, page))
}

// A page a policy forbids the owner errands on is given no button to be
// let read.
func TestTaskErrandOwner_NoButtonLetsAPageNoErrandMayHave(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	q := r.askedToRead(page)
	require.Equal(t, []any{"let"}, q["presses"], "control")
	r.guards("no-errand-on-the-page", `forbid (principal == Iam::User::"`+r.user("bob").String()+
		`", action == Iam::Action::"document.errand", resource == Iam::Document::"`+grn.New("acme", "document", page).String()+`");`)
	assert.Equal(t, []any{}, r.asked("bob")["presses"])
}

// Where the organization wrote policies, the bots the policy service
// lets read a page read what is written there of the task.
func TestTaskErrandOwner_ABotAPermitLetsInIsAReaderOfTheTasksWords(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	other, _ := r.botOfBob()
	page := r.topPage("Plan")
	r.links(page)
	status, out := r.notes(page)
	require.Equal(t, http.StatusConflict, status, out)
	status, out = r.answers("bob", r.asked("bob")["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	r.again()
	status, out = r.notes(page)
	require.Equal(t, http.StatusCreated, status, "control: the organization is let: %v", out)

	ctx, relay := context.Background(), relaygrpc.New(r.rp.client)
	at := policyrelay.Write{Writer: r.user("ada"), Org: orgRootGRN("acme"), ID: "bot-reads-plan"}
	require.NoError(t, relay.Create(ctx, at, "bot-reads-plan", policyrelay.Body{Kind: policyrelay.KindPermit,
		Text: `permit (principal == Iam::Bot::"` + other.GRN.String() +
			`", action == Iam::Action::"document.read", resource == Iam::Document::"` + grn.New("acme", "document", page).String() + `");`}))
	require.NoError(t, relay.Activate(ctx, at))

	status, out = r.notes(page)
	require.Equal(t, http.StatusConflict, status, out)
	q := r.asked("bob")
	assert.Equal(t, true, q["task"])
	var told []any
	for _, reader := range q["readers"].([]any) {
		told = append(told, reader.(map[string]any)["id"])
	}
	// The organization's members were let already, and its bots not.
	assert.Contains(t, told, other.GRN.String())
	assert.NotContains(t, told, r.bot)
}

// An organization with more members than the policy service is asked
// about still lets its owner answer: of the task's words the service is
// asked about bots alone, its people being read from the page's sharing.
func TestTaskErrandOwner_MembersAreNotCountedForTheTasksWords(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	execSQL(t, r.pool, `INSERT INTO users (grn, nickname, created_at, updated_at)
		SELECT 'grn:root/iam/user/many-' || i, 'many', now(), now() FROM generate_series(1, 1000) i`)
	execSQL(t, r.pool, `INSERT INTO org_members (org_grn, user_grn, role, created_at)
		SELECT $1, 'grn:root/iam/user/many-' || i, 'member', now() FROM generate_series(1, 1000) i`,
		orgRootGRN("acme").String())
	// The organization has a policy of its own, so the service is asked.
	r.guards("not-cy", `forbid (principal == Iam::User::"`+r.user("cy").String()+`", action, resource);`)
	other, _ := r.botOfBob()
	page := r.topPage("Plan")
	r.links(page)

	status, out := r.notes(page)
	require.Equal(t, http.StatusConflict, status, out)
	q := r.asked("bob")
	require.Equal(t, []any{"let", "start_over"}, q["presses"], "%v", q)
	var told []any
	for _, reader := range q["readers"].([]any) {
		told = append(told, reader.(map[string]any)["id"])
	}
	assert.Contains(t, told, other.GRN.String())
	status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	r.again()
	status, out = r.notes(page)
	assert.Equal(t, http.StatusCreated, status, out)
}

type relayNotRead struct{ policyrelay.Service }

func (relayNotRead) WroteAny(context.Context, grn.GRN) (bool, error) {
	return false, errors.New("the relay is away")
}

// Where who may read what was read cannot be told, the task is answered
// without its previews and the errand begins a new conversation.
func TestTaskErrandOwner_ARelayThatIsAwayLeavesTheTaskAndTheRunStanding(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.links(page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	r.srv.WithPolicyRelay(relayNotRead{relaygrpc.New(r.rp.client)})
	assert.Equal(t, map[string]any{page: "unavailable"}, r.shown())
	stop(r)
	assert.Equal(t, true, r.again()["fresh"])
}

// stop has the errand wait for its PC again.
func stop(r taskRun) {
	r.t.Helper()
	execSQL(r.t, r.pool, `UPDATE task_errands SET state = 'waiting', session_id = NULL, run_key = NULL, heard_at = NULL`)
}

// A run goes on in no conversation that has read what somebody in the
// task may not.
func TestTaskErrandOwner_AConversationSomebodyInTheTaskMayNotReadIsNotGoneOnWith(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.shut("cy", page)
	r.links(page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	stop(r)
	require.Equal(t, false, r.again()["fresh"], "control: everybody in the task may read it")
	stop(r)
	r.adds("cy")
	assert.Equal(t, true, r.again()["fresh"])
}

// What was let of a task's readers is of the conversation and the
// errand it was let in.
func TestTaskErrandOwner_WhatWasLetOfReadersStaysWhereItWasLet(t *testing.T) {
	for name, move := range map[string]string{
		"another conversation": `UPDATE cowork_errand_pages SET conversation = conversation + 1 WHERE errand_id = $1`,
		"another errand":       `UPDATE cowork_errand_pages SET errand_id = gen_random_uuid() WHERE errand_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			r, _, q := refusedForReaders(t)
			status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
			require.Equal(t, http.StatusOK, status, out)
			r.again()
			execSQL(t, r.pool, move, r.errand)
			status, out = r.comments()
			assert.Equal(t, http.StatusConflict, status, out)
		})
	}
}

// beforeComment has then happen once a comment was asked about and
// before it is kept.
type beforeComment struct {
	task.Repository
	then func()
}

func (b beforeComment) Comment(ctx context.Context, org grn.GRN, by task.Actor, id, comment, body string) (task.Comment, error) {
	b.then()
	return b.Repository.Comment(ctx, org, by, id, comment, body)
}

// A comment is kept for the people the policy service was asked about.
func TestTaskErrandOwner_AReaderAddedAsACommentIsKeptHasItAskedAgain(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.shut("cy", page)
	r.links(page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	r.srv.WithTasks(beforeComment{Repository: r.tasks, then: func() { r.adds("cy") }})
	status, out = r.comments()
	assert.Equal(t, http.StatusConflict, status, out)
	assert.NotEqual(t, "cowork.errand_readers", out["reason"], "it is to be asked again: %v", out)
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM task_comments`))
}

// A write on a page is held to the people the task has, and to what was
// read, as it is kept.
func TestTaskErrandOwner_APageWriteIsHeldToWhatIsThereAsItIsKept(t *testing.T) {
	edit := func(r taskRun, page string) (int, map[string]any) {
		return r.asRun(http.MethodPost, pages+"/"+page+"/edits", map[string]any{"version": 1, "blocks": []map[string]any{{"text": "found"}}})
	}
	opened := func(t *testing.T) (taskRun, string) {
		r := newTaskReader(t, map[string]any{"outside": false})
		page := r.topPage("Plan")
		r.editedBy(page, "bob")
		r.links(page)
		return r, page
	}
	t.Run("somebody added since", func(t *testing.T) {
		r, page := opened(t)
		r.srv.WithTasks(beforeHold{Repository: r.tasks, then: func() {
			execSQL(t, r.pool, `INSERT INTO task_people (org_grn, task_id, who_grn, reader) VALUES ($1, $2, $3, true) ON CONFLICT DO NOTHING`,
				orgRootGRN("acme").String(), r.task, r.user("cy").String())
		}})
		status, out := edit(r, page)
		assert.Equal(t, http.StatusForbidden, status, "cy does not read the page: %v", out)
		assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_changes WHERE errand_id = $1`, r.errand))
	})
	t.Run("a page read since", func(t *testing.T) {
		r, page := opened(t)
		narrow := r.topPage("Narrow")
		r.editedBy(narrow, "bob")
		r.links(narrow)
		r.srv.WithTasks(beforeHold{Repository: r.tasks, then: func() {
			execSQL(t, r.pool, `INSERT INTO cowork_errand_reads (node_id, org_grn, bot_grn, conversation, page_id)
				VALUES ($1, $2, $3, 1, $4) ON CONFLICT DO NOTHING`, r.task, orgRootGRN("acme").String(), r.bot, narrow)
		}})
		status, out := edit(r, page)
		require.Equal(t, http.StatusOK, status, out)
		assert.Equal(t, "applied", out["outcome"], "asked again, everybody may read it: %v", out)
	})
}

// A mark that comes between the run's read being kept and the words
// being loaded marks the run too.
func TestTaskErrandOwner_AMarkThatComesAsWordsAreReadMarksTheRun(t *testing.T) {
	for name, c := range map[string]struct{ late, route string }{
		"a page":    {`UPDATE cowork_nodes SET outside = true WHERE id = NEW.page_id`, "/pages/"},
		"blocks":    {`UPDATE cowork_nodes SET outside = true WHERE id = NEW.page_id`, "/blocks/"},
		"a comment": {`UPDATE cowork_comments SET outside = true WHERE node_id = NEW.page_id`, "/comments/"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTaskReader(t, map[string]any{"outside": false})
			page := r.topPage("Plan")
			r.links(page)
			status, out := r.as("ada", http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "first"})
			require.Equal(t, http.StatusCreated, status, out)
			execSQL(t, r.pool, `UPDATE cowork_nodes SET outside = false WHERE id = $1`, page)
			execSQL(t, r.pool, `UPDATE cowork_comments SET outside = false WHERE node_id = $1`, page)
			// The database is the next test's too.
			t.Cleanup(func() { execSQL(t, r.pool, `DROP FUNCTION IF EXISTS late_mark() CASCADE`) })
			execSQL(t, r.pool, `CREATE FUNCTION late_mark() RETURNS trigger LANGUAGE plpgsql AS
				'BEGIN `+c.late+`; RETURN NULL; END'`)
			// At commit, after the read's own look at the marks.
			execSQL(t, r.pool, `CREATE CONSTRAINT TRIGGER late_mark AFTER INSERT ON cowork_errand_reads
				DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION late_mark()`)
			path := map[string]string{
				"/pages/": pages + "/" + page, "/blocks/": pages + "/" + page + "/blocks",
				"/comments/": nodes + "/" + page + "/comments",
			}[c.route]
			status, out = r.asRun(http.MethodGet, path, nil)
			require.Equal(t, http.StatusOK, status, out)
			assert.True(t, r.writesMarked())
		})
	}
}

// A conversation's reads and who signed an errand are the
// organization's they were kept in.
func TestTaskErrandOwner_ReadsAndSignaturesStayInTheirOrganization(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.links(page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	ctx, other := context.Background(), orgRootGRN("globex")
	kept := func(org grn.GRN) []string {
		got, err := r.store.TaskReads(ctx, document.TaskReading{Org: org, Task: r.task, Bot: r.bot, Conversation: 1})
		require.NoError(t, err)
		return got
	}
	assert.Equal(t, []string{page}, kept(orgRootGRN("acme")), "control")
	assert.Empty(t, kept(other))
	tx, err := r.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback(ctx)) }()
	signed := func(org grn.GRN) int {
		got, err := r.tasks.SignedErrands(ctx, tx, org, []string{r.errand, uuid.NewString()})
		require.NoError(t, err)
		return len(got)
	}
	assert.Equal(t, 1, signed(orgRootGRN("acme")), "control")
	assert.Zero(t, signed(other))
}
