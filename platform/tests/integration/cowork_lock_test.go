package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

// deadlocks counts the statements of a pool postgres ended for a
// deadlock, which the store runs again and answers nothing of.
type deadlocks struct{ seen atomic.Int64 }

func (d *deadlocks) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (d *deadlocks) TraceQueryEnd(_ context.Context, _ *pgx.Conn, q pgx.TraceQueryEndData) {
	if pgxerr.IsDeadlock(q.Err) {
		d.seen.Add(1)
	}
}

// newLockWorld makes a page in a store on a pool whose deadlocks are
// counted, and found soon. Nobody listens to its pages.
func newLockWorld(t *testing.T, name string) (liveWorld, *deadlocks) {
	t.Helper()
	d := &deadlocks{}
	l := liveWorld{w: newRegistrationWorld(t, name), engine: yjsEngine(t)}
	l.store = documentpg.New(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.ConnConfig.Tracer = d
		cfg.ConnConfig.RuntimeParams["deadlock_timeout"] = "50ms"
	}), l.engine, spaceKeys(t))
	l.page = l.make(t, "Plan", "", "one\n")
	return l, d
}

// TestCoworkLocks_WhatIsDoneToATreeTogetherMeetsNoDeadlock runs
// reverts, take-backs, writes, comments, moves, trips to the trash and
// back, lists and public links, on one tree at the same time.
func TestCoworkLocks_WhatIsDoneToATreeTogetherMeetsNoDeadlock(t *testing.T) {
	ctx := context.Background()
	l, seen := newLockWorld(t, "locks")
	ada, bob, root := l.w.owner.String(), l.w.sender.String(), l.page.ID
	var upper, all []string
	for i := range 3 {
		up := l.make(t, fmt.Sprintf("Upper %d", i), root, "one\n").ID
		upper, all = append(upper, up), append(all, up)
		for j := range 4 {
			all = append(all, l.make(t, fmt.Sprintf("Lower %d %d", i, j), up, "one\n").ID)
		}
	}
	at := time.Now()
	time.Sleep(10 * time.Millisecond)

	one := func(ids []string) string { return ids[rand.IntN(len(ids))] }
	values := []map[string]json.RawMessage{
		{"status": json.RawMessage(`"todo"`)}, {"status": json.RawMessage(`"doing"`)}, {"size": json.RawMessage(`"L"`)},
	}
	granted := func(id string, under bool) document.Grant {
		w, err := l.store.Writes(ctx, l.w.org, id, "", under)
		g := document.Grant{Pages: map[string]bool{}, Stamp: w.Stamp}
		assert.NoError(t, err)
		for _, p := range w.Pages {
			g.Pages[p] = true
		}
		return g
	}
	acts := map[string]func() error{
		"revert": func() error {
			id := one(append([]string{root}, upper...))
			_, err := l.store.Revert(ctx, l.w.org, ada, id, "", document.Revert{At: at, Under: true, Grant: granted(id, true)})
			return err
		},
		"take back": func() error {
			id := one(all)
			_, _, err := l.store.TakeBack(ctx, l.w.org, ada, id, "", document.TakeBack{Principal: bob, Since: 1, Grant: granted(id, false)})
			return err
		},
		"write": func() error {
			body := fmt.Sprintf("one\n%d\n", rand.IntN(1000))
			n, err := l.store.Node(ctx, l.w.org, one(all))
			if err != nil {
				return err
			}
			_, err = l.store.ChangeNode(ctx, l.w.org, bob, n.ID, document.NodeChange{Body: &body, Version: n.Version})
			return err
		},
		"set": func() error {
			_, err := l.store.SetProperties(ctx, l.w.org, bob, one(all), 0, values[rand.IntN(len(values))])
			return err
		},
		"change of a sheet": func() error {
			n, err := l.store.Node(ctx, l.w.org, one(append([]string{root}, upper...)))
			if err != nil {
				return err
			}
			// Now with a property of its own, now without: the pages
			// under it lose what they hold for it.
			sheet := cowork.NewSheet()
			if n.Sheet == nil || len(n.Sheet.Properties) == 0 {
				sheet.Properties = []cowork.Definition{{ID: "size", Name: "Size", Kind: cowork.KindText}}
			}
			under, err := l.store.Unfitted(ctx, l.w.org, n.ID, func(*cowork.Sheet) cowork.Sheet { return sheet })
			if err != nil {
				return err
			}
			_, err = l.store.ChangeSheet(ctx, l.w.org, bob, n.ID, sheet, n.Version, under)
			return err
		},
		"comment": func() error {
			on := onPage(l.w.org, one(all))
			begun, err := l.store.Comment(ctx, on, bob, document.CommentDraft{Body: "noted [@Ada](person:" + ada + ")"},
				document.CommentTelling{Readers: map[string]bool{ada: true}})
			if err != nil {
				return err
			}
			_, err = l.store.Comment(ctx, on, bob, document.CommentDraft{Body: "so it is", Thread: begun.ID}, document.CommentTelling{})
			return err
		},
		"list of the comments": func() error {
			_, err := l.store.Comments(ctx, onPage(l.w.org, one(all)), openThreads)
			return err
		},
		"comment on words": func() error {
			id := one(all)
			n, err := l.store.Node(ctx, l.w.org, id)
			if err != nil || n.Body == "" {
				return err
			}
			words := strings.SplitN(n.Body, "\n", 2)[0]
			_, err = l.store.Comment(ctx, onPage(l.w.org, id), bob, onWords("these", words), document.CommentTelling{})
			return err
		},
		"change of a comment": func() error {
			return l.onComment(ctx, one(all), func(on document.CommentsOn, id string) error {
				body := []string{"noted again", "noted again [@Ada](person:" + ada + ")"}[rand.IntN(2)]
				_, err := l.store.ChangeComment(ctx, on, bob, id, document.CommentChange{Body: &body}, document.CommentTelling{Readers: map[string]bool{ada: true}})
				return err
			})
		},
		"resolve": func() error {
			return l.onComment(ctx, one(all), func(on document.CommentsOn, id string) error {
				resolved := rand.IntN(2) == 0
				_, err := l.store.ChangeComment(ctx, on, ada, id, document.CommentChange{Resolved: &resolved}, document.CommentTelling{})
				return err
			})
		},
		"delete of a comment": func() error {
			return l.onComment(ctx, one(all), func(on document.CommentsOn, id string) error {
				return l.store.DeleteComment(ctx, on, ada, id, true)
			})
		},
		"make": func() error {
			_, err := l.store.CreateNode(ctx, l.w.org, bob, document.NodeDraft{Title: "New", Kind: document.NodePage, Parent: one(upper)})
			return err
		},
		"move": func() error {
			id, to := one(all[1:]), one(upper)
			n, err := l.store.Node(ctx, l.w.org, id)
			if err != nil {
				return err
			}
			left, err := l.store.ListedAbove(ctx, l.w.org, n.Parent)
			if err != nil {
				return err
			}
			joined, err := l.store.ListedAbove(ctx, l.w.org, to)
			if err != nil {
				return err
			}
			_, err = l.store.MoveNode(ctx, l.w.org, bob, id, document.NodeMove{Parent: to, Left: left, Joined: joined})
			return err
		},
		"trash": func() error {
			id := one(all)
			under, err := l.store.ListedUnder(ctx, l.w.org, id)
			if err != nil {
				return err
			}
			_, err = l.store.TrashNode(ctx, l.w.org, bob, id, under)
			return err
		},
		"share": func() error {
			listed := rand.IntN(2) == 0
			_, err := l.store.SetShares(ctx, l.w.org, ada, one(all[1:]), []document.ShareDraft{
				{Recipient: ada, Role: document.RoleManage}, {Recipient: bob, Role: document.RoleEdit}}, &listed)
			return err
		},
		"publish": func() error {
			id := one(all)
			above, err := l.store.ListedAbove(ctx, l.w.org, id)
			if err != nil {
				return err
			}
			_, err = l.store.Publish(ctx, l.w.org, ada, id, above)
			return err
		},
		// A page that is in the trash: of any page most are not, and a
		// busy machine may never happen on one that is.
		"restore": func() error {
			var id string
			err := l.w.pool.QueryRow(ctx, `SELECT id::text FROM cowork_nodes
				WHERE org_grn = $1 AND trashed_at IS NOT NULL ORDER BY random() LIMIT 1`, l.w.org.String()).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return document.ErrNotTrashed
			}
			if err != nil {
				return err
			}
			_, err = l.store.RestoreNode(ctx, l.w.org, bob, id, document.NodeRestore{ToTop: true})
			return err
		},
	}
	// Comments, which are quick, wait a little so they do not hold every
	// page always. What moves pages waits, so a revert that asked who may
	// change them is not always too late, and most pages are out of the
	// trash.
	paced := map[string]time.Duration{"trash": 200 * time.Millisecond, "restore": 20 * time.Millisecond, "move": 100 * time.Millisecond, "make": 100 * time.Millisecond,
		"share": 200 * time.Millisecond, "publish": 50 * time.Millisecond,
		"comment": 30 * time.Millisecond, "comment on words": 30 * time.Millisecond, "list of the comments": 30 * time.Millisecond,
		"change of a comment": 30 * time.Millisecond, "resolve": 30 * time.Millisecond, "delete of a comment": 30 * time.Millisecond}
	l.together(t, seen, acts, paced)
	countedBytes(t, l, "after the load")
}

// TestCoworkLocks_WhatIsDoneToCopiesTogetherMeetsNoDeadlock runs what is
// written on shared personal pages, whom they are shared with and all
// that is said on them, by their owner and by whom they are shared with,
// at the same time, beside comments that tell the same people on a page.
func TestCoworkLocks_WhatIsDoneToCopiesTogetherMeetsNoDeadlock(t *testing.T) {
	ctx := context.Background()
	l, seen := newLockWorld(t, "copylocks")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	sources := []string{"n-1", "n-2"}
	for _, source := range sources {
		_, err := l.store.PutCopy(ctx, ada, source, document.CopyWrite{Name: "Diary", Body: "one\n"})
		require.NoError(t, err)
		_, err = l.store.SetCopyShares(ctx, ada, source, []document.ShareDraft{{Recipient: bob, Role: document.RoleEdit}})
		require.NoError(t, err)
	}
	one := func(ids []string) string { return ids[rand.IntN(len(ids))] }
	// onACopy runs fn on one of the copies, as its owner and as bob, whom
	// it is shared with.
	onACopy := func(fn func(c document.Copy, mine, bobs document.CommentsOn) error) error {
		c, err := l.store.Copy(ctx, ada, one(sources))
		if err != nil || len(c.Shares) == 0 {
			return err
		}
		return fn(c, onCopy(ada, c.Source), document.CommentsOn{Recipient: bob, Share: c.Shares[0].ID})
	}
	// onSaid runs fn on the conversation on a copy that was last said in.
	onSaid := func(fn func(mine, bobs document.CommentsOn, id string) error) error {
		return onACopy(func(_ document.Copy, mine, bobs document.CommentsOn) error {
			held, err := l.store.Comments(ctx, mine, openThreads)
			if err != nil || len(held.Threads) == 0 {
				return err
			}
			return fn(mine, bobs, held.Threads[0].First.ID)
		})
	}
	acts := map[string]func() error{
		"write of a copy": func() error {
			return onACopy(func(c document.Copy, _, _ document.CommentsOn) error {
				_, err := l.store.PutCopy(ctx, ada, c.Source, document.CopyWrite{Name: c.Name, Body: fmt.Sprintf("one\n%d\n", rand.IntN(1000)), Version: c.Version})
				return err
			})
		},
		"write of what is shared": func() error {
			return onACopy(func(c document.Copy, _, bobs document.CommentsOn) error {
				_, err := l.store.ChangeShared(ctx, bob, bobs.Share, fmt.Sprintf("%d\none\n", rand.IntN(1000)), c.Version)
				return err
			})
		},
		"share of a copy": func() error {
			return onACopy(func(c document.Copy, _, _ document.CommentsOn) error {
				role := []document.ShareRole{document.RoleComment, document.RoleEdit}[rand.IntN(2)]
				_, err := l.store.SetCopyShares(ctx, ada, c.Source, []document.ShareDraft{{Recipient: bob, Role: role}})
				return err
			})
		},
		"comment on a copy": func() error {
			return onACopy(func(_ document.Copy, mine, bobs document.CommentsOn) error {
				begun, err := l.store.Comment(ctx, bobs, bob, onWords("these [@Ada](person:"+ada+")", "one"), document.CommentTelling{})
				if err != nil {
					return err
				}
				_, err = l.store.Comment(ctx, mine, ada, document.CommentDraft{Body: "so it is [@Bob](person:" + bob + ")", Thread: begun.ID}, document.CommentTelling{})
				return err
			})
		},
		"change of a comment on a copy": func() error {
			return onSaid(func(_, bobs document.CommentsOn, id string) error {
				body := []string{"these again", "these again [@Ada](person:" + ada + ")"}[rand.IntN(2)]
				_, err := l.store.ChangeComment(ctx, bobs, bob, id, document.CommentChange{Body: &body}, document.CommentTelling{})
				return err
			})
		},
		"resolve on a copy": func() error {
			return onSaid(func(mine, _ document.CommentsOn, id string) error {
				resolved := rand.IntN(2) == 0
				_, err := l.store.ChangeComment(ctx, mine, ada, id, document.CommentChange{Resolved: &resolved}, document.CommentTelling{})
				return err
			})
		},
		"delete of a comment on a copy": func() error {
			return onSaid(func(mine, _ document.CommentsOn, id string) error {
				return l.store.DeleteComment(ctx, mine, ada, id, true)
			})
		},
		"list on a copy": func() error {
			return onACopy(func(_ document.Copy, _, bobs document.CommentsOn) error {
				_, err := l.store.Comments(ctx, bobs, openThreads)
				return err
			})
		},
		"comment on a page": func() error {
			_, err := l.store.Comment(ctx, onPage(l.w.org, l.page.ID), bob, document.CommentDraft{Body: "noted [@Ada](person:" + ada + ")"},
				document.CommentTelling{Readers: map[string]bool{ada: true}})
			return err
		},
	}
	paced := map[string]time.Duration{}
	for name := range acts {
		paced[name] = 10 * time.Millisecond
	}
	l.together(t, seen, acts, paced)
	countedCopies(t, l, len(sources))
	countedBytes(t, l, "after the load")
}

// together runs two of each act at the same time, waiting before each as
// paced says, and holds that none meets a deadlock or fails but by a
// refusal.
func (l liveWorld) together(t *testing.T, seen *deadlocks, acts map[string]func() error, paced map[string]time.Duration) {
	t.Helper()
	var wg sync.WaitGroup
	var mu sync.Mutex
	done, refused := map[string]int{}, map[string]int{}
	until := time.Now().Add(lockLoad(t))
	// What a busy machine left undone, as the others were always first,
	// runs on without them, beside restores so a page is out of the trash.
	running := func(name string) bool {
		if time.Now().Before(until) {
			return true
		}
		mu.Lock()
		defer mu.Unlock()
		return (done[name] == 0 || name == "restore" && len(done) < len(acts)) && time.Now().Before(until.Add(30*time.Second))
	}
	for name, act := range acts {
		for range 2 {
			wg.Go(func() {
				for running(name) {
					time.Sleep(paced[name])
					err := act()
					if err == nil {
						mu.Lock()
						done[name]++
						mu.Unlock()
						continue
					}
					// Another got there first, which each refuses by name.
					if k := errorx.KindOf(err); !assert.Contains(t, []errorx.Kind{
						errorx.KindAborted, errorx.KindFailedPrecondition, errorx.KindInvalidArgument,
						errorx.KindNotFound, errorx.KindAlreadyExists, errorx.KindPermissionDenied, errorx.KindResourceExhausted,
					}, k, "%s: %v", name, err) {
						return
					}
					mu.Lock()
					refused[name+": "+err.Error()]++
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	t.Logf("done: %v\nrefused: %v", done, refused)
	for name := range acts {
		assert.Positive(t, done[name], "%s was never done", name)
	}
	assert.Zero(t, seen.seen.Load(), "deadlocks")
}

// lockLoad is how long the load runs: longer where
// GARAM_TEST_LOCK_LOAD, a duration, asks for it.
func lockLoad(t *testing.T) time.Duration {
	t.Helper()
	v := os.Getenv("GARAM_TEST_LOCK_LOAD")
	if v == "" {
		return 4 * time.Second
	}
	d, err := time.ParseDuration(v)
	require.NoError(t, err)
	return d
}

// TestCoworkLocks_ADeadlockIsRunAgain holds that a write postgres ends
// for a deadlock is made from its start, once the other is done.
func TestCoworkLocks_ADeadlockIsRunAgain(t *testing.T) {
	ctx := context.Background()
	l, seen := newLockWorld(t, "again")
	child := l.make(t, "Child", l.page.ID, "one\n")

	// The other locks the page and then the one above it, which no
	// function of the store does, and finds a deadlock later than the
	// store.
	held, err := l.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	const lock = `SELECT id FROM cowork_nodes WHERE id = $1 FOR UPDATE`
	_, err = held.Exec(ctx, `SET LOCAL deadlock_timeout = '1min'`)
	require.NoError(t, err)
	_, err = held.Exec(ctx, lock, child.ID)
	require.NoError(t, err)
	set := make(chan error, 1)
	go func() {
		_, err := l.store.SetProperties(ctx, l.w.org, l.w.owner.String(), child.ID, 0, map[string]json.RawMessage{"status": json.RawMessage(`"doing"`)})
		set <- err
	}()
	require.Eventually(t, func() bool {
		return countRows(t, l.w.pool, `SELECT count(*) FROM pg_locks WHERE NOT granted AND pid IN
			(SELECT pid FROM pg_stat_activity WHERE datname = current_database())`) > 0
	}, 10*time.Second, 5*time.Millisecond)
	_, err = held.Exec(ctx, lock, l.page.ID)
	require.NoError(t, err)
	require.NoError(t, held.Commit(ctx))
	require.NoError(t, <-set)
	assert.EqualValues(t, 1, seen.seen.Load())
	n := l.read(t, child.ID)
	assert.JSONEq(t, `"doing"`, string(n.Properties["status"]))
	assert.Equal(t, child.Version+1, n.Version, "it is made once")
}

var errEngine = errors.New("the engine stopped")

// brokenEngine cannot undo.
type brokenEngine struct{ document.Engine }

func (brokenEngine) TakeBack([]byte, [][]byte, []bool) ([]byte, error) { return nil, errEngine }

// TestCoworkHistory_ATakeBackTheEngineFailsChangesNothing holds that a
// text that cannot be undone fails the whole take-back, and is not read
// as one with nothing to undo.
func TestCoworkHistory_ATakeBackTheEngineFailsChangesNothing(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "broken")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	since := l.write(t, ada, id, "start\n").Version
	l.write(t, bob, id, "start\nBOB\n")
	was := l.set(t, bob, id, "status", "doing")

	of := document.TakeBack{Principal: bob, Since: since, Grant: l.grant(t, id, false)}
	version, kept, err := documentpg.New(l.w.pool, brokenEngine{l.engine}, spaceKeys(t)).TakeBack(ctx, l.w.org, ada, id, "", of)
	require.ErrorIs(t, err, errEngine)
	assert.Zero(t, version)
	assert.Empty(t, kept)
	now := l.read(t, id)
	assert.Equal(t, was.Version, now.Version)
	assert.Equal(t, "start\nBOB\n", now.Body)
	assert.JSONEq(t, `"doing"`, string(now.Properties["status"]))

	_, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: bob, Since: since})
	require.NoError(t, err)
	now = l.read(t, id)
	assert.Equal(t, "start\n", now.Body)
	assert.NotContains(t, now.Properties, "status")
}
