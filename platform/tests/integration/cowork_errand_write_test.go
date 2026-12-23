package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// lets is a policy service that lets every reader read every page.
func lets(ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// child makes a page of Ada's under parent.
func (w runWorld) child(parent, title string) string {
	w.t.Helper()
	n, err := w.store.CreateNode(context.Background(), w.w.org, w.ada, document.NodeDraft{
		Title: title, Parent: parent, Given: document.Given{Reach: w.reach(parent)},
	})
	require.NoError(w.t, err)
	return n.ID
}

// member is one more member of the organization, called name.
func (w runWorld) member(name string) string {
	w.t.Helper()
	who := grn.New(grn.RootOwner, user.ServiceType, name+"-"+w.w.org.Identifier)
	require.NoError(w.t, w.w.users.Create(context.Background(), user.New(who, name)))
	require.NoError(w.t, w.w.orgs.AddMember(context.Background(), org.NewMembership(w.w.org, who, org.RoleMember)))
	return who.String()
}

// registered is a bot Ada registered with the organization.
func (w runWorld) registered(name string) string {
	w.t.Helper()
	d := offer
	d.Name = name
	asked, err := w.w.store.Request(context.Background(), w.w.org, w.w.owner, d)
	require.NoError(w.t, err)
	b, err := w.w.store.Approve(context.Background(), asked.GRN, asked.SoulVersion)
	require.NoError(w.t, err)
	return b.GRN.String()
}

func (w runWorld) version(id string) int {
	w.t.Helper()
	n, err := w.store.Node(context.Background(), w.w.org, id)
	require.NoError(w.t, err)
	return n.Version
}

// listed has a page shared only to those of who.
func (w runWorld) listed(id string, who ...string) {
	w.t.Helper()
	only, shares := true, []document.ShareDraft{}
	for _, p := range who {
		shares = append(shares, document.ShareDraft{Recipient: p, Role: document.RoleManage})
	}
	_, err := w.store.SetShares(context.Background(), w.w.org, w.ada, id, shares, &only)
	require.NoError(w.t, err)
}

// opened has a page listed before follow what is above it again.
func (w runWorld) opened(id string) {
	w.t.Helper()
	only := false
	_, err := w.store.SetShares(context.Background(), w.w.org, w.ada, id, []document.ShareDraft{}, &only)
	require.NoError(w.t, err)
}

func (w runWorld) read(word document.ErrandWord, ids ...string) map[string]bool {
	w.t.Helper()
	out, err := w.store.ReadOnErrand(context.Background(), word, ids, lets)
	require.NoError(w.t, err)
	return out
}

// under is the store of a write to target in a run, where the policy
// service lets everybody read all that was read.
func (w runWorld) under(word document.ErrandWord, page, target string) document.NodeStore {
	w.t.Helper()
	read, err := w.store.ErrandRead(context.Background(), page, word.Bot)
	require.NoError(w.t, err)
	asked, _ := lets(read)
	return w.store.Under(document.ErrandWrite{Word: word, Target: target, Asked: asked})
}

func (w runWorld) progress(word document.ErrandWord, page string) error {
	return w.under(word, page, page).MoveTask(context.Background(), w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
}

func (w runWorld) comment(word document.ErrandWord, page string) (document.Comment, error) {
	return w.under(word, page, page).Comment(context.Background(), document.CommentsOn{Org: w.w.org, Node: page}, word.Bot,
		document.CommentDraft{Body: "noted"}, document.CommentTelling{Readers: map[string]bool{w.ada: true, w.bob: true}})
}

// TestCoworkErrandWrites_SayTheBotAndWhose holds ADR-0395 decision 19 at
// the store: nothing a run writes is its owner's, and what it wrote
// keeps the bot's name and its owner when the bot is gone.
func TestCoworkErrandWrites_SayTheBotAndWhose(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-writes")
	page, e, word := w.taken()
	require.NoError(t, w.progress(word, page))
	_, err := w.comment(word, page)
	require.NoError(t, err)
	made, err := w.under(word, page, page).CreateNode(ctx, w.w.org, word.Bot, document.NodeDraft{Title: "Notes", Parent: page, Body: text("one\n"),
		Given: document.Given{Reach: w.reach(page)}})
	require.NoError(t, err)
	assert.Equal(t, word.Bot, made.Author)
	answers, _, err := w.under(word, page, page).EditBlocks(ctx, w.w.org, word.Bot, page, "", false,
		[]document.PageEdit{{Blocks: []document.BlockEdit{{Text: text("done")}}}})
	require.NoError(t, err)
	require.NoError(t, answers[0].Err)
	require.True(t, answers[0].Applied())

	require.NoError(t, w.bots.DeletePersonal(ctx, w.w.sender, w.scout, errandDesk))
	want := document.ErrandAuthor{Bot: word.Bot, BotName: e.BotName, Owner: w.bob}
	named := want
	require.NoError(t, w.w.pool.QueryRow(ctx, `SELECT nickname FROM users WHERE grn = $1`, w.bob).Scan(&named.OwnerName))

	moves, err := w.store.Moves(ctx, w.w.org, page, "", 100)
	require.NoError(t, err)
	assert.Equal(t, document.MoveKind(cowork.MoveProgress), moves[0].Kind)
	assert.Equal(t, word.Bot, moves[0].By)
	assert.Equal(t, &want, moves[0].On)
	assert.Nil(t, moves[len(moves)-1].On, "control: a person's own move")

	whole, err := listfilter.ParsePage(nil, nil, document.ThreadsPerPage)
	require.NoError(t, err)
	said, err := w.store.Comments(ctx, document.CommentsOn{Org: w.w.org, Node: page}, document.CommentQuery{Page: whole})
	require.NoError(t, err)
	require.Len(t, said.Threads, 1)
	first := said.Threads[0].First
	assert.Equal(t, word.Bot, first.Author)
	assert.Equal(t, e.BotName, first.Name)
	assert.Equal(t, &named, first.On)

	versions, err := w.store.Versions(ctx, w.w.org, page, "")
	require.NoError(t, err)
	assert.Equal(t, []document.ErrandAuthor{named}, versions[0].On, "the history says it too")
	for id, version := range map[string]int{page: answers[0].Version, made.ID: 1} {
		v, err := w.store.Version(ctx, w.w.org, id, "", version)
		require.NoError(t, err)
		assert.Contains(t, v.Authors, word.Bot)
		assert.Equal(t, []document.ErrandAuthor{named}, v.On)
		n, err := w.store.Node(ctx, w.w.org, id)
		require.NoError(t, err)
		assert.Equal(t, word.Bot, n.Editor)
	}
	after, _, err := w.store.EditBlocks(ctx, w.w.org, w.ada, page, "", false, []document.PageEdit{{Blocks: []document.BlockEdit{{Text: text("read")}}}})
	require.NoError(t, err)
	together, err := w.store.Version(ctx, w.w.org, page, "", after[0].Version)
	require.NoError(t, err)
	require.Subset(t, together.Authors, []string{w.ada, word.Bot}, "control: one version holds both")
	assert.Equal(t, []document.ErrandAuthor{named}, together.On)
	begun, err := w.store.Version(ctx, w.w.org, page, "", 1)
	require.NoError(t, err)
	assert.Empty(t, begun.On, "control: a person's own version")
	var owners int
	require.NoError(t, w.w.pool.QueryRow(ctx, `SELECT count(*) FROM cowork_changes WHERE errand_id IS NOT NULL AND by_grn = $1`, w.bob).Scan(&owners))
	assert.Zero(t, owners)
}

// TestCoworkErrandWrites_AreOfTheRunAtWork holds that the write reads the
// errand again in its own transaction.
func TestCoworkErrandWrites_AreOfTheRunAtWork(t *testing.T) {
	w := newRunWorld(t, "errand-at-work")
	page, e, word := w.taken()
	for name, bent := range map[string]document.ErrandWord{
		"another run":     w.word(e, 2, w.desk, runKey("a")),
		"another session": w.word(e, 1, w.laptop, runKey("a")),
		"another key":     w.word(e, 1, w.desk, runKey("b")),
	} {
		assert.ErrorIs(t, w.progress(bent, page), document.ErrErrandState, name)
	}
	other := w.give(w.ada, w.bob, nil)
	_, err := w.under(word, page, other).Comment(context.Background(), document.CommentsOn{Org: w.w.org, Node: other}, word.Bot,
		document.CommentDraft{Body: "noted"}, document.CommentTelling{})
	assert.ErrorIs(t, err, document.ErrErrandPage, "another task")

	execSQL(t, w.w.pool, `UPDATE orgs SET errands = false WHERE grn = $1`, w.w.org.String())
	assert.ErrorIs(t, w.progress(word, page), document.ErrErrandOff)
	execSQL(t, w.w.pool, `UPDATE orgs SET errands = true WHERE grn = $1`, w.w.org.String())
	require.NoError(t, w.progress(word, page), "control")

	require.NoError(t, w.store.ReleaseErrand(context.Background(), w.w.org, w.bob, page))
	assert.ErrorIs(t, w.progress(word, page), document.ErrErrandOver)
}

// TestCoworkErrandWrites_AReturnEndsTheErrandAndAWaitDoesNot holds that a
// task given back is no turn of the owner's.
func TestCoworkErrandWrites_AReturnEndsTheErrandAndAWaitDoesNot(t *testing.T) {
	w := newRunWorld(t, "errand-return")
	move := func(kind cowork.Move) string {
		page, e, word := w.taken()
		require.NoError(t, w.under(word, page, page).MoveTask(context.Background(), w.w.org, w.bob, page,
			document.TaskStep{Move: kind, Over: w.task(page).Last.ID, Note: "why"}))
		events := w.events(e.ID)
		return events[len(events)-1]
	}
	assert.Equal(t, "working", move(cowork.MoveWait))
	assert.Equal(t, "over returned", move(cowork.MoveReturn))
	assert.Equal(t, "over done", move(cowork.MoveFinish))
}

// TestCoworkErrandReads_AreThePagesEveryReaderOfTheTaskReads holds
// ADR-0395 decision 14 of what a run reads by itself.
func TestCoworkErrandReads_AreThePagesEveryReaderOfTheTaskReads(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-reads")
	page, _, word := w.taken()
	open, narrow := w.child(page, "Open"), w.child(page, "Narrow")
	below := w.child(narrow, "Below")
	w.listed(narrow, w.ada, w.bob)
	outside := w.child(w.page.ID, "Outside")
	assert.Equal(t, map[string]bool{page: true, open: true}, w.read(word, page, open, narrow, below, outside, "no page"))
	read, err := w.store.ErrandRead(ctx, page, word.Bot)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{page, open}, read)

	// The same people on both lists read both.
	w.listed(page, w.ada, w.bob)
	assert.Equal(t, map[string]bool{narrow: true, below: true}, w.read(word, narrow, below))

	// A share of the task's page alone lets its reader read nothing under it.
	only := true
	_, err = w.store.SetShares(ctx, w.w.org, w.ada, page, []document.ShareDraft{
		{Recipient: w.ada, Role: document.RoleManage}, {Recipient: w.bob, Role: document.RoleManage},
		{Recipient: w.member("cy"), Role: document.RoleView, PageOnly: true},
	}, &only)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{page: true}, w.read(word, page, open))
	w.opened(page)
	assert.Equal(t, map[string]bool{open: true}, w.read(word, open), "control")

	link, err := w.store.Publish(ctx, w.w.org, w.ada, page, nil)
	require.NoError(t, err)
	require.NotEmpty(t, link.Token)
	assert.Empty(t, w.read(word, open), "whoever has the task's public link does not read the page")
	require.NoError(t, w.store.Unpublish(ctx, w.w.org, page))

	none, err := w.store.ReadOnErrand(ctx, word, []string{open}, func([]string) (map[string]bool, error) { return nil, nil })
	require.NoError(t, err)
	assert.Empty(t, none, "what the policy service does not let through")
	execSQL(t, w.w.pool, `UPDATE cowork_nodes SET trashed_at = now() WHERE id = $1`, open)
	assert.Empty(t, w.read(word, open), "a page in the trash")
	word.Run = 2
	_, err = w.store.ReadOnErrand(ctx, word, []string{page}, lets)
	assert.ErrorIs(t, err, document.ErrErrandState)
}

// TestCoworkErrandReads_ABotOfTheOrganizationsReadsByAShareAlone holds
// decision 14 for whoever is no member: a page every member reads is not
// one a bot reads.
func TestCoworkErrandReads_ABotOfTheOrganizationsReadsByAShareAlone(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-bots")
	hal := w.registered("Hal")
	give := func(id string, pageOnly bool) {
		t.Helper()
		_, err := w.store.SetShares(ctx, w.w.org, w.ada, id, []document.ShareDraft{{Recipient: hal, Role: document.RoleView, PageOnly: pageOnly}}, nil)
		require.NoError(t, err)
	}
	comment := func(word document.ErrandWord, page, on string) error {
		_, err := w.under(word, page, on).Comment(ctx, document.CommentsOn{Org: w.w.org, Node: on}, word.Bot,
			document.CommentDraft{Body: "noted"}, document.CommentTelling{Readers: map[string]bool{w.ada: true, w.bob: true}})
		return err
	}
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	give(page, true)
	assert.Equal(t, map[string]bool{page: true}, w.read(word, page, under), "it is given the task's page and nothing under it")
	give(page, false)
	assert.Equal(t, map[string]bool{under: true}, w.read(word, under))
	require.NoError(t, comment(word, page, under), "control: it reads both")
	give(under, false)
	w.opened(page)
	assert.ErrorIs(t, comment(word, page, under), document.ErrErrandReaders, "it reads the page and not the task")

	team := grn.New("errand-bots", "group", "eng")
	require.NoError(t, w.w.orgs.CreateGroup(ctx, org.NewGroup(team, "eng", w.w.org)))
	// The world names its people under another organization than its own.
	execSQL(t, w.w.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, team.String(), w.ada)
	halGRN, err := grn.Parse(hal)
	require.NoError(t, err)
	require.NoError(t, w.w.orgs.AddGroupMember(ctx, team, halGRN))
	page, _, word = w.taken()
	under = w.child(page, "Notes")
	assert.Equal(t, map[string]bool{under: true}, w.read(word, under), "control")
	_, err = w.store.SetShares(ctx, w.w.org, w.ada, page, []document.ShareDraft{{Recipient: team.String(), Role: document.RoleView, PageOnly: true}}, nil)
	require.NoError(t, err)
	assert.Empty(t, w.read(word, under), "a bot in a team that is given the page")
}

// TestCoworkErrandWrites_WaitOnTheOwnerWhereAReaderDidNotReadIt holds the
// other half of decision 14, and what the next run is told.
func TestCoworkErrandWrites_WaitOnTheOwnerWhereAReaderDidNotReadIt(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-readers")
	narrowed := func() (string, document.Errand, document.ErrandWord) {
		page, e, word := w.taken()
		under := w.child(page, "Notes")
		require.Equal(t, map[string]bool{under: true}, w.read(word, under))
		w.listed(under, w.ada, w.bob)
		return page, e, word
	}
	for name, write := range map[string]func(document.ErrandWord, string) error{
		"a move":    w.progress,
		"a comment": func(word document.ErrandWord, page string) error { _, err := w.comment(word, page); return err },
		"a page": func(word document.ErrandWord, page string) error {
			_, err := w.under(word, page, page).CreateNode(ctx, w.w.org, word.Bot, document.NodeDraft{Title: "Copy", Parent: page, Given: document.Given{Reach: w.reach(page)}})
			return err
		},
		"an edit": func(word document.ErrandWord, page string) error {
			_, _, err := w.under(word, page, page).EditBlocks(ctx, w.w.org, word.Bot, page, "", false, []document.PageEdit{{Blocks: []document.BlockEdit{{Text: text("copied")}}}})
			return err
		},
	} {
		page, e, word := narrowed()
		before, version := w.task(page), w.version(page)
		err := write(word, page)
		require.ErrorIs(t, err, document.ErrErrandReaders, name)
		assert.True(t, errorx.IsKind(err, errorx.KindPermissionDenied), "%s: %v", name, err)
		assert.Equal(t, cowork.ErrandAsking, w.state(e.ID), name)
		assert.Equal(t, before.Last.ID, w.task(page).Last.ID, name)
		assert.Equal(t, version, w.version(page), name)
		assert.ErrorIs(t, w.hear(word), document.ErrErrandState, name)
	}

	page, _, word := w.taken()
	later := w.child(page, "Later")
	w.read(word, later)
	err := w.store.Under(document.ErrandWrite{Word: word, Target: page, Asked: map[string]bool{}}).MoveTask(ctx, w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
	require.ErrorIs(t, err, document.ErrErrandReadMore, "a page nobody was asked about")
	require.NoError(t, w.hear(word), "and nobody is asked for it")
	err = w.store.Under(document.ErrandWrite{Word: word, Target: page, Asked: map[string]bool{later: false}}).MoveTask(ctx, w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
	require.ErrorIs(t, err, document.ErrErrandReaders, "what the policy service says")
}

// TestCoworkErrandRuns_AConversationThatReadTooMuchIsBegunAnew holds what
// takeMyErrand answers by decision 14.
func TestCoworkErrandRuns_AConversationThatReadTooMuchIsBegunAnew(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-fresh")
	page, e, word := w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	next := func(run int, asked map[string]bool) document.ErrandRun {
		t.Helper()
		require.NoError(t, w.store.StopErrand(ctx, w.bob, e.ID, w.desk, run, document.ErrandCutOff))
		require.NoError(t, w.store.RestartErrand(ctx, w.bob, e, run))
		held, err := w.store.Errand(ctx, w.bob, e.ID)
		require.NoError(t, err)
		out, err := w.store.TakeErrand(ctx, w.bob, held, document.ErrandTaker{PC: errandDesk, Session: w.desk, Key: runKey("a"), Asked: asked})
		require.NoError(t, err)
		return out
	}
	went := next(1, map[string]bool{under: true})
	assert.Equal(t, 1, went.Conversation)
	assert.False(t, went.Fresh)
	w.listed(under, w.ada, w.bob)
	anew := next(2, map[string]bool{under: true})
	assert.Equal(t, 2, anew.Conversation)
	assert.True(t, anew.Fresh)
	read, err := w.store.ErrandRead(ctx, page, word.Bot)
	require.NoError(t, err)
	assert.Empty(t, read)
	require.NoError(t, w.progress(w.word(e, 3, w.desk, runKey("a")), page))
}

// TestCoworkErrandWrites_AShareAndAWriteAreOneAfterTheOther holds that a
// write waits for a share that is being made, and is held to it.
func TestCoworkErrandWrites_AShareAndAWriteAreOneAfterTheOther(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-share")
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	w.listed(page, w.ada, w.bob)
	w.listed(under, w.ada, w.bob)
	require.Equal(t, map[string]bool{under: true}, w.read(word, under))
	require.NoError(t, w.progress(word, page), "control")

	step := document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "copied"}
	share, err := w.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = share.Rollback(ctx) }()
	_, err = share.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.w.org.String())
	require.NoError(t, err)
	_, err = share.Exec(ctx, `UPDATE cowork_nodes SET listed_only = false WHERE id = $1`, page)
	require.NoError(t, err)
	to := w.under(word, page, page)
	wrote := started(func() error { return to.MoveTask(ctx, w.w.org, w.bob, page, step) })
	require.Eventually(t, func() bool {
		return countRows(t, w.w.pool, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) > 0
	}, 10*time.Second, 10*time.Millisecond, "the write waits for the share")
	require.NoError(t, share.Commit(ctx))
	assert.ErrorIs(t, <-wrote, document.ErrErrandReaders)
}

// TestCoworkErrandReaders_AreWhoeverAPolicyMayLetRead holds whom the
// policy service is asked about.
func TestCoworkErrandReaders_AreWhoeverAPolicyMayLetRead(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-org-readers")
	who, err := w.store.OrgReaders(ctx, w.w.org, 1001)
	require.NoError(t, err)
	assert.Subset(t, who, []string{w.ada, w.bob})
	some, err := w.store.OrgReaders(ctx, w.w.org, 1)
	require.NoError(t, err)
	assert.Len(t, some, 1)
}
