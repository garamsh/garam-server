package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// botWork is an organization with a bot of its own, which a person gives
// work. Its owner gave the bot the turn it holds.
type botWork struct {
	cardWorld
	tasks     *taskpg.Store
	giver, by task.Actor
}

func newBotWork(t *testing.T, name string) botWork {
	t.Helper()
	w := newTaskAskerWorld(t, name)
	return botWork{
		cardWorld: w, tasks: taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks)),
		giver: task.Actor{ID: w.sender.String()}, by: task.Actor{ID: w.bot.String(), Bot: true},
	}
}

// run is a bot an operator runs for the organization.
func (w botWork) run(id string) grn.GRN {
	w.t.Helper()
	b := grn.New(w.org.Identifier, bot.ServiceType, id)
	execSQL(w.t, w.pool, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
		VALUES ($1, $2, 'ready', 'connected', now(), now())`, b.String(), w.org.String())
	return b
}

func (w botWork) made(by task.Actor, title, to string) task.State {
	w.t.Helper()
	d := task.Draft{ID: uuid.NewString(), Title: title, Assignee: to}
	if by.Bot {
		d.Accountable = w.giver.ID
	}
	s, err := w.tasks.Make(context.Background(), w.org, by, d)
	require.NoError(w.t, err)
	return s
}

func (w botWork) moved(by task.Actor, s task.State, step task.Step) task.State {
	w.t.Helper()
	step.Over = s.Last.ID
	s, err := w.tasks.Move(context.Background(), w.org, by, s.ID, step)
	require.NoError(w.t, err)
	return s
}

// waiting is a task of title the bot returned with note.
func (w botWork) waiting(title, note string) task.State {
	w.t.Helper()
	return w.moved(w.by, w.made(w.giver, title, w.by.ID), task.Step{Move: rules.MoveReturn, Note: note})
}

// workedRow is a row of a list as it is sent.
type workedRow struct {
	Bot  struct{ ID string }
	At   time.Time
	Said string
	Task *struct{ ID, Title string }
}

// read has who get path, and answers the status, the body and its rows.
func (w botWork) read(who grn.GRN, path string) (int, string, []workedRow) {
	w.t.Helper()
	r, err := http.NewRequest(http.MethodGet, w.server.URL+"/v1/orgs/"+w.org.Identifier+path, nil)
	require.NoError(w.t, err)
	r.Header.Set("Authorization", "Bearer "+w.sessions[who])
	res, err := http.DefaultClient.Do(r)
	require.NoError(w.t, err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	require.NoError(w.t, err)
	var list struct{ Tasks []workedRow }
	require.NoError(w.t, json.Unmarshal(body, &list), "%s", body)
	return res.StatusCode, string(body), list.Tasks
}

// TestOrgWork_WhoIsInATaskAloneReadsWhichItIs holds garam ADR-0490
// decision 3: an administrator is told that it waits, and not what it is.
func TestOrgWork_WhoIsInATaskAloneReadsWhichItIs(t *testing.T) {
	w := newBotWork(t, "botwork")
	finished := "/bots/" + w.bot.Identifier + "/finished-tasks"
	waits := w.waiting("Count the parcels", "Which warehouse?")
	done := w.moved(w.by, w.made(w.giver, "Sweep the yard", w.by.ID), task.Step{Move: rules.MoveFinish, Note: "Swept"})

	for path, of := range map[string]struct {
		task        task.State
		title, said string
		at          time.Time
	}{
		"/work/waiting": {waits, "Count the parcels", "Which warehouse?", waits.Last.At},
		finished:        {done, "Sweep the yard", "Swept", done.Last.At},
	} {
		status, body, rows := w.read(w.sender, path)
		require.Equal(t, http.StatusOK, status, body)
		require.Len(t, rows, 1, body)
		require.NotNil(t, rows[0].Task, body)
		assert.Equal(t, of.title, rows[0].Task.Title)
		assert.Equal(t, of.said, rows[0].Said)

		for _, who := range []grn.GRN{w.admin, w.owner} {
			status, body, rows = w.read(who, path)
			require.Equal(t, http.StatusOK, status, body)
			require.Len(t, rows, 1, body)
			assert.Equal(t, w.by.ID, rows[0].Bot.ID)
			assert.WithinDuration(t, of.at, rows[0].At, time.Millisecond)
			assert.Nil(t, rows[0].Task, body)
			for _, secret := range []string{of.title, of.said, of.task.ID, w.giver.ID} {
				assert.NotContains(t, body, secret, "%s of %s", path, who)
			}
		}
	}

	// A reader is in a task too.
	_, err := w.tasks.SetReaders(context.Background(), w.org, w.giver, waits.ID, []string{w.admin.String()}, waits.Version)
	require.NoError(t, err)
	_, body, rows := w.read(w.admin, "/work/waiting")
	require.Len(t, rows, 1)
	assert.NotNil(t, rows[0].Task, body)
	// Nobody who may read no task is told of one.
	w.decisions.forbid(w.admin, org.ActionTaskRead)
	_, body, rows = w.read(w.admin, "/work/waiting")
	require.Len(t, rows, 1)
	assert.Nil(t, rows[0].Task, body)
}

// TestOrgWork_CountsWhatEachBotFinishedInThirtyDays, as its list does.
func TestOrgWork_CountsWhatEachBotFinishedInThirtyDays(t *testing.T) {
	ctx := context.Background()
	w := newBotWork(t, "botcount")
	other := w.run("botcount-run")
	w.waiting("Count the parcels", "How?")
	var done []task.State
	for i := range 3 {
		done = append(done, w.moved(w.by, w.made(w.giver, fmt.Sprint("Done ", i), w.by.ID), task.Step{Move: rules.MoveFinish}))
	}
	// One finished longer ago, and those a person finished.
	execSQL(t, w.pool, `UPDATE tasks SET done_at = now() - interval '31 days' WHERE id = $1`, done[0].ID)
	w.moved(w.giver, w.made(w.giver, "Theirs", w.giver.ID), task.Step{Move: rules.MoveFinish})
	asks := w.by
	asks.Messages = true
	w.moved(w.giver, w.made(asks, "Given by the bot", w.giver.ID), task.Step{Move: rules.MoveFinish})
	given := w.made(w.giver, "Taken back", w.by.ID)
	given = w.moved(w.giver, given, task.Step{Move: rules.MoveAssign, To: w.giver.ID})
	w.moved(w.giver, given, task.Step{Move: rules.MoveFinish})

	status, body, _ := w.read(w.admin, "/work/bots")
	require.Equal(t, http.StatusOK, status, body)
	var list struct {
		Bots []struct {
			Bot                             struct{ ID string }
			Finished                        int
			ProvisioningState, RuntimeState string
		}
	}
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	got := map[string]int{}
	for _, b := range list.Bots {
		got[b.Bot.ID] = b.Finished
		if b.Bot.ID == other.String() {
			assert.Equal(t, []string{"ready", "connected"}, []string{b.ProvisioningState, b.RuntimeState})
		} else {
			assert.Empty(t, b.ProvisioningState+b.RuntimeState, "its place reports neither")
		}
	}
	assert.Equal(t, map[string]int{w.by.ID: 2, other.String(): 0}, got)

	_, body, rows := w.read(w.sender, "/bots/"+w.bot.Identifier+"/finished-tasks")
	require.Len(t, rows, 2, body)
	assert.Equal(t, "Done 2", rows[0].Task.Title, "the last one first")

	// A bot another person owns, on their PC, is in none of them.
	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	theirs := requested.GRN
	w.moved(task.Actor{ID: theirs.String(), Bot: true, Owner: w.owner.String()}, w.made(task.Actor{ID: w.owner.String()}, "On my PC", theirs.String()),
		task.Step{Move: rules.MoveReturn, Note: "Look"})
	for _, path := range []string{"/work/bots", "/work/waiting"} {
		_, body, _ = w.read(w.owner, path)
		assert.NotContains(t, body, theirs.String(), path)
	}
	status, body, _ = w.read(w.owner, "/bots/"+theirs.Identifier+"/finished-tasks")
	assert.Equal(t, http.StatusNotFound, status, body)
}

// TestOrgWork_ATaskWaitsForAPerson: one whose next step is a bot's, or
// that the bot does still, is not in the list.
func TestOrgWork_ATaskWaitsForAPerson(t *testing.T) {
	w := newBotWork(t, "botwaits")
	w.made(w.giver, "Not begun", w.by.ID)
	w.moved(w.by, w.made(w.giver, "Under way", w.by.ID), task.Step{Move: rules.MoveTake})
	other := task.Actor{ID: w.run("botwaits-two").String(), Bot: true, Messages: true}
	w.moved(w.by, w.made(other, "For a bot", w.by.ID), task.Step{Move: rules.MoveReturn, Note: "Look"})
	w.waiting("First", "One?")
	second := w.made(w.giver, "Second", w.by.ID)
	w.moved(w.by, second, task.Step{Move: rules.MoveAsk, To: w.giver.ID, Note: "I am stuck", Ask: &rules.Question{Text: "Two?"}})

	_, body, rows := w.read(w.sender, "/work/waiting")
	require.Len(t, rows, 2, body)
	assert.Equal(t, "Second", rows[0].Task.Title, "the one that waited last first")
	assert.Equal(t, "Two?", rows[0].Said, "the question, before the note beside it")
	assert.Equal(t, "One?", rows[1].Said)
}

// TestOrgWork_SaysTheBotsOwnWords: a question of who gave the task that is
// still open is neither what the task waits with nor what it ended with.
func TestOrgWork_SaysTheBotsOwnWords(t *testing.T) {
	w := newBotWork(t, "botsaid")
	askedBy := func(title string) task.State {
		return w.moved(w.giver, w.made(w.giver, title, w.giver.ID),
			task.Step{Move: rules.MoveAssign, To: w.by.ID, Ask: &rules.Question{Text: "Done by noon?"}})
	}
	w.moved(w.by, askedBy("Returned"), task.Step{Move: rules.MoveReturn, Note: "Look at it"})
	w.moved(w.by, askedBy("Finished"), task.Step{Move: rules.MoveFinish, Note: "Counted"})

	_, body, rows := w.read(w.sender, "/work/waiting")
	require.Len(t, rows, 1, body)
	assert.Equal(t, "Look at it", rows[0].Said)
	_, body, rows = w.read(w.sender, "/bots/"+w.bot.Identifier+"/finished-tasks")
	require.Len(t, rows, 1, body)
	assert.Equal(t, "Counted", rows[0].Said)
}

// TestOrgWork_IsReadByWhoIsInTheOrganizationNow: not by a member of
// another, nor by one who is suspended, and of no organization whose tasks
// were not moved yet.
func TestOrgWork_IsReadByWhoIsInTheOrganizationNow(t *testing.T) {
	ctx := context.Background()
	w := newBotWork(t, "botworkwho")
	w.waiting("Count the parcels", "Which?")
	paths := []string{"/work/bots", "/work/waiting", "/bots/" + w.bot.Identifier + "/finished-tasks"}
	all := func(who grn.GRN, want int) {
		t.Helper()
		for _, path := range paths {
			status, body, _ := w.read(who, path)
			assert.Equal(t, want, status, "%s: %s", path, body)
			if want != http.StatusOK {
				assert.NotContains(t, body, w.by.ID, path)
			}
		}
	}
	stranger, theirs := w.owner, grnOf("org", "botworkwho-other")
	all(stranger, http.StatusOK)
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(theirs, "other")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(theirs, stranger, org.RoleOwner)))
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, stranger, ""))
	all(stranger, http.StatusForbidden)

	_, err := w.orgs.SuspendMember(ctx, w.org, w.sender, "")
	require.NoError(t, err)
	for _, path := range paths[1:] {
		status, body, rows := w.read(w.sender, path)
		require.Equal(t, http.StatusOK, status, body)
		assert.Empty(t, rows, "%s, where the decision is of before the suspension", path)
	}
	w.decisions.forbid(w.sender, org.ActionBotRead)
	all(w.sender, http.StatusForbidden)

	all(w.admin, http.StatusOK)
	execSQL(t, w.pool, `DELETE FROM task_moving WHERE org_grn = $1`, w.org.String())
	all(w.admin, http.StatusNotFound)
}

// TestOrgWork_ABotThatIsGoneIsInNone: neither its work nor its count.
func TestOrgWork_ABotThatIsGoneIsInNone(t *testing.T) {
	w := newBotWork(t, "botgone")
	w.waiting("Count the parcels", "Which?")
	w.moved(w.by, w.made(w.giver, "Sweep the yard", w.by.ID), task.Step{Move: rules.MoveFinish})
	finished := "/bots/" + w.bot.Identifier + "/finished-tasks"
	_, body, rows := w.read(w.sender, finished)
	require.Len(t, rows, 1, body)

	execSQL(t, w.pool, `DELETE FROM bot_declarations WHERE id = $1`, w.bot.Identifier)
	_, body, rows = w.read(w.sender, "/work/waiting")
	assert.Empty(t, rows, body)
	_, body, _ = w.read(w.sender, "/work/bots")
	assert.NotContains(t, body, w.by.ID)
	status, body, _ := w.read(w.sender, finished)
	assert.Equal(t, http.StatusNotFound, status, body)
}

// TestOrgWork_ABotIsToldWhatWhoAskedItIsIn holds garam ADR-0490 decision
// 5 for a bot of the organization's.
func TestOrgWork_ABotIsToldWhatWhoAskedItIsIn(t *testing.T) {
	w := newBotWork(t, "botasks")
	w.waiting("The sender's", "Theirs?")
	owner := task.Actor{ID: w.owner.String()}
	w.moved(w.by, w.made(owner, "The owner's", w.by.ID), task.Step{Move: rules.MoveReturn, Note: "Ours?"})
	titles := func(scope ...string) []string {
		res, err := w.asCardBotWith(scope...).ListWorkWaitingWithResponse(context.Background(), w.org.Identifier, nil)
		require.NoError(t, err)
		require.NotNil(t, res.JSON200, "%s", res.Body)
		require.Len(t, res.JSON200.Tasks, 2)
		out := []string{}
		for _, r := range res.JSON200.Tasks {
			if r.Task != nil {
				out = append(out, r.Task.Title)
			}
		}
		return out
	}
	// A token of the organization's bot is asked about as the organization's.
	w.decisions.permit(w.org, org.ActionBotRead)
	w.decisions.permit(w.org, org.ActionTaskRead)
	both := []string{org.ActionBotRead, org.ActionTaskRead}
	assert.Equal(t, []string{"The owner's"}, titles(both...), "the owner asked it")
	assert.Empty(t, titles(org.ActionBotRead))
	w.alsoAsks(w.sender)
	assert.Empty(t, titles(both...), "two asked, and neither is in the other's")
}

// TestOrgWork_IsOfItsOrganization holds the lists of one from a member of
// another.
func TestOrgWork_IsOfItsOrganization(t *testing.T) {
	ctx := context.Background()
	w := newBotWork(t, "botworkours")
	w.waiting("Count the parcels", "Which?")
	l := task.WorkListing{Bots: []string{w.by.ID}, Who: w.giver.ID, Named: []string{w.giver.ID}, Max: 10}
	got, err := w.tasks.Work(ctx, w.org, l)
	require.NoError(t, err)
	require.Len(t, got.Work, 1)

	eve, other := grnOf("user", "botworkours-eve"), grnOf("org", "botworktheirs")
	require.NoError(t, w.users.Create(ctx, user.New(eve, "Eve")))
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "botworktheirs")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, eve, org.RoleOwner)))
	l.Who, l.Named = eve.String(), []string{eve.String()}
	for _, of := range []grn.GRN{w.org, other} {
		got, err = w.tasks.Work(ctx, of, l)
		require.NoError(t, err)
		assert.Empty(t, got.Work, "%s", of)
		counts, err := w.tasks.Finished(ctx, of, l.Who, l.Bots, time.Time{})
		require.NoError(t, err)
		assert.Empty(t, counts, "%s", of)
	}
}

// TestOrgWork_AListOfFiftyIsAFixedNumberOfStatements, pages without a
// gap, and has a token that tells nothing.
func TestOrgWork_AListOfFiftyIsAFixedNumberOfStatements(t *testing.T) {
	ctx := context.Background()
	w := newBotWork(t, "botworkmany")
	var asked atomic.Int32
	cfg := w.pool.Config().Copy()
	cfg.ConnConfig.Tracer = statementsNaming{"", &asked}
	counted, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(counted.Close)
	store := taskpg.New(keySpace(t, counted).Scoped(seal.Tasks))
	l := task.WorkListing{Bots: []string{w.by.ID}, Who: w.giver.ID, Named: []string{w.giver.ID}, Max: 50}
	statements := func() (int32, task.WorkListed) {
		t.Helper()
		_, err := store.Work(ctx, w.org, l)
		require.NoError(t, err)
		asked.Store(0)
		got, err := store.Work(ctx, w.org, l)
		require.NoError(t, err)
		return asked.Load(), got
	}
	w.waiting("Task 0", "Which?")
	one, _ := statements()
	for i := 1; i < 60; i++ {
		w.waiting(fmt.Sprint("Task ", i), "Which?")
	}
	many, page := statements()
	require.Len(t, page.Work, 50)
	assert.Equal(t, one, many)

	require.NotEmpty(t, page.Next)
	assert.NotContains(t, page.Next, page.Work[49].Task.ID)
	seen := map[string]bool{}
	for _, p := range page.Work {
		seen[p.Task.ID] = true
	}
	l.After = page.Next
	rest, err := store.Work(ctx, w.org, l)
	require.NoError(t, err)
	require.Len(t, rest.Work, 10)
	assert.Empty(t, rest.Next)
	for _, p := range rest.Work {
		seen[p.Task.ID] = true
	}
	assert.Len(t, seen, 60)
	for _, bad := range []string{"x", page.Next + "A", url.QueryEscape("grn:x")} {
		l.After = bad
		_, err = store.Work(ctx, w.org, l)
		assert.ErrorIs(t, err, listfilter.ErrToken, bad)
	}

	// A token is of its own list: not of what was done, of another bot's,
	// or of another organization's.
	l.After = page.Next
	done := l
	done.DoneSince = time.Now().AddDate(0, 0, -30)
	_, err = store.Work(ctx, w.org, done)
	require.ErrorIs(t, err, listfilter.ErrToken, "of what was done")
	done.After = ""
	for i := range 2 {
		w.moved(w.by, w.made(w.giver, fmt.Sprint("Done ", i), w.by.ID), task.Step{Move: rules.MoveFinish})
	}
	done.Max = 1
	first, err := store.Work(ctx, w.org, done)
	require.NoError(t, err)
	require.NotEmpty(t, first.Next)
	done.After = first.Next
	second, err := store.Work(ctx, w.org, done)
	require.NoError(t, err)
	assert.Len(t, second.Work, 1)
	done.Bots = []string{w.run("botworkmany-two").String()}
	_, err = store.Work(ctx, w.org, done)
	require.ErrorIs(t, err, listfilter.ErrToken, "of another bot's")
	other := grnOf("org", "botworkmany-other")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "other")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, w.sender, org.RoleOwner)))
	_, err = store.Work(ctx, other, l)
	require.ErrorIs(t, err, listfilter.ErrToken, "of another organization's")
}
