package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errandWritesMigration is the last migration the page store reads and
// writes the columns of. A test that takes a schema there names it.
const errandWritesMigration = sealedMessagesMigration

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
	return w.store.Under(document.ErrandWrite{Word: word, Target: target, Asked: document.ErrandAsked{Lets: asked}})
}

func (w runWorld) progress(word document.ErrandWord, page string) error {
	return w.under(word, page, page).MoveTask(context.Background(), w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
}

func (w runWorld) comment(word document.ErrandWord, page string) (document.Comment, error) {
	return w.under(word, page, page).Comment(context.Background(), document.CommentsOn{Org: w.w.org, Node: page}, word.Bot,
		document.CommentDraft{Body: "noted"}, document.CommentTelling{Readers: map[string]bool{w.ada: true, w.bob: true}})
}

// TestCoworkErrandWrites_SayTheBotAndWhose holds ADR-0395 decision 19
// at the store: nothing a run writes is its owner's, and what it wrote
// keeps the bot's name and its owner when the bot is gone.
func TestCoworkErrandWrites_SayTheBotAndWhose(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-writes")
	page, e, word := w.taken()
	require.NoError(t, w.progress(word, page))
	noted, err := w.comment(word, page)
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

	picked := botlook.Look{Color: "mint", Head: "beret"}
	assert.Equal(t, picked, e.BotLook)
	_, _, err = botrecord.DeclarePersonal(ctx, w.bots, w.w.sender,
		botrecord.Declaration{Name: "Scout", PC: errandDesk, Look: botlook.Look{Color: "coral"}})
	require.NoError(t, err)
	assert.Equal(t, picked, w.task(page).Errand.BotLook, "drawn anew, the errand keeps the look it was picked with")
	require.NoError(t, w.bots.DeletePersonal(ctx, w.w.sender, w.scout, errandDesk))
	want := document.ErrandAuthor{Bot: word.Bot, BotName: e.BotName, Owner: w.bob, BotLook: picked}
	named := want
	require.NoError(t, w.w.pool.QueryRow(ctx, `SELECT nickname FROM users WHERE grn = $1`, w.bob).Scan(&named.OwnerName))

	assert.Equal(t, &named, noted.On)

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

// TestCoworkErrandWrites_ABotPickedAgainIsOneAndAsItWasLast holds what
// is said of a bot that wrote on two errands of a page with another
// name and look on each: a version names it once, as on the later, and
// a notice as on the errand that told it, when the bot is gone too.
func TestCoworkErrandWrites_ABotPickedAgainIsOneAndAsItWasLast(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-again")
	page, _, word := w.taken()
	write := func(word document.ErrandWord, body string) {
		t.Helper()
		answers, _, err := w.under(word, page, page).EditBlocks(ctx, w.w.org, word.Bot, page, "", false,
			[]document.PageEdit{{Blocks: []document.BlockEdit{{Text: text(body)}}}})
		require.NoError(t, err)
		require.NoError(t, answers[0].Err)
	}
	write(word, "first")
	on := document.CommentsOn{Org: w.w.org, Node: page}
	begun, err := w.store.Comment(ctx, on, w.ada, document.CommentDraft{Body: "how far"}, document.CommentTelling{})
	require.NoError(t, err)
	noted, err := w.under(word, page, page).Comment(ctx, on, word.Bot, document.CommentDraft{Body: "half", Thread: begun.Thread},
		document.CommentTelling{Readers: map[string]bool{w.ada: true}})
	require.NoError(t, err)

	require.NoError(t, w.store.ReleaseErrand(ctx, w.w.org, w.bob, page))
	last := botlook.Look{Color: "coral", Tool: "pen"}
	_, _, err = botrecord.DeclarePersonal(ctx, w.bots, w.w.sender,
		botrecord.Declaration{Name: "Scout", PC: errandDesk, DisplayName: "정찰", Look: last})
	require.NoError(t, err)
	require.NoError(t, w.assign(page, w.draft(page, w.scout)))
	again := *w.task(page).Errand
	_, err = w.take(again, w.desk, runKey("c"))
	require.NoError(t, err)
	word = w.word(again, 1, w.desk, runKey("c"))
	write(word, "second")
	require.NoError(t, w.under(word, page, page).MoveTask(ctx, w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveFinish, Over: w.task(page).Last.ID}))
	require.NoError(t, w.bots.DeletePersonal(ctx, w.w.sender, w.scout, errandDesk))

	versions, err := w.store.Versions(ctx, w.w.org, page, "")
	require.NoError(t, err)
	named := 0
	for _, v := range versions {
		if len(v.On) == 0 {
			continue
		}
		named++
		require.Len(t, v.On, 1, "one bot is named once")
	}
	require.Positive(t, named)
	assert.Equal(t, "정찰", versions[0].On[0].BotName)
	assert.Equal(t, last, versions[0].On[0].BotLook)

	told, err := w.store.Notices(ctx, document.NoticeQuery{Who: w.w.owner, Max: 10})
	require.NoError(t, err)
	by := map[string]document.Notice{}
	for _, n := range told {
		by[n.Comment] = n
	}
	assert.Equal(t, "정찰", by[""].ByName, "%+v", told)
	assert.Equal(t, last, by[""].ByLook)
	assert.Equal(t, "Scout", by[noted.ID].ByName, "%+v", told)
	assert.Equal(t, botlook.Look{Color: "mint", Head: "beret"}, by[noted.ID].ByLook)
}

// TestCoworkErrandWrites_AreOfTheRunAtWork holds that the write reads
// the errand again in its own transaction.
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

// TestCoworkErrandWrites_AReturnEndsTheErrandAndAWaitDoesNot holds that
// a task given back is no turn of the owner's.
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

	// A share of the task's page alone lets its reader read nothing under
	// it.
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
// decision 14 for whoever is no member: a page every member reads is
// not one a bot reads.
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

// TestCoworkErrandWrites_WaitOnTheOwnerWhereAReaderDidNotReadIt holds
// the other half of decision 14, and what the next run is told.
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
		assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), "%s: %v", name, err)
		assert.Equal(t, cowork.ErrandAsking, w.state(e.ID), name)
		assert.Equal(t, before.Last.ID, w.task(page).Last.ID, name)
		assert.Equal(t, version, w.version(page), name)
		assert.ErrorIs(t, w.hear(word), document.ErrErrandState, name)
	}

	page, _, word := w.taken()
	later := w.child(page, "Later")
	w.read(word, later)
	err := w.store.Under(document.ErrandWrite{Word: word, Target: page, Asked: document.ErrandAsked{Lets: map[string]bool{}}}).MoveTask(ctx, w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
	require.ErrorIs(t, err, document.ErrErrandReadMore, "a page nobody was asked about")
	require.NoError(t, w.hear(word), "and nobody is asked for it")
	err = w.store.Under(document.ErrandWrite{Word: word, Target: page, Asked: document.ErrandAsked{Lets: map[string]bool{later: false}}}).MoveTask(ctx, w.w.org, w.bob, page,
		document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
	require.ErrorIs(t, err, document.ErrErrandReaders, "what the policy service says")
}

// TestCoworkErrandRuns_AConversationThatReadTooMuchIsBegunAnew holds
// what takeMyErrand answers by decision 14.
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
		out, err := w.store.TakeErrand(ctx, w.bob, held, document.ErrandTaker{PC: errandDesk, Session: w.desk, Key: runKey("a"), Asked: document.ErrandAsked{Lets: asked}})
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

// TestCoworkErrandWrites_AShareAndAWriteAreOneAfterTheOther holds that
// a write waits for a share that is being made, and is held to it.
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
	assert.Subset(t, who, []document.ErrandReader{{ID: w.ada}, {ID: w.bob}})
	hal := w.registered("Hal")
	who, err = w.store.OrgReaders(ctx, w.w.org, 1001)
	require.NoError(t, err)
	assert.Contains(t, who, document.ErrandReader{ID: hal, Owner: w.w.owner.String()}, "a bot with whom it answers to")
	some, err := w.store.OrgReaders(ctx, w.w.org, 1)
	require.NoError(t, err)
	assert.Len(t, some, 1)
}

// notice is what who was last told of the page, and by whom.
func (w runWorld) notice(page, who string) (kind, by string) {
	w.t.Helper()
	err := w.w.pool.QueryRow(context.Background(),
		`SELECT kind, by_grn FROM cowork_notices WHERE node_id = $1 AND user_grn = $2 AND comment_id IS NULL`, page, who).Scan(&kind, &by)
	if !errors.Is(err, pgx.ErrNoRows) {
		require.NoError(w.t, err)
	}
	return kind, by
}

// TestCoworkErrandWrites_AMoveIsTheBotsEverywhere holds decision 19 of
// each move that changes the page: its change, its version, whom it
// tells, and what taking the bot's changes back finds.
func TestCoworkErrandWrites_AMoveIsTheBotsEverywhere(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-moves-say")
	for _, c := range []struct {
		kind  cowork.Move
		by    string
		tells string
	}{
		{cowork.MoveFinish, w.ada, "done"},
		{cowork.MoveFinish, w.bob, "done"},
		{cowork.MoveWait, w.ada, ""},
		{cowork.MoveReturn, w.ada, "review"},
	} {
		name := string(c.kind) + " of a task by " + c.by
		page := w.give(c.by, w.bob, nil)
		require.NoError(t, w.assign(page, w.draft(page, w.scout)))
		e := *w.task(page).Errand
		_, err := w.take(e, w.desk, runKey("a"))
		require.NoError(t, err)
		word := w.word(e, 1, w.desk, runKey("a"))
		before, was := w.version(page), w.task(page).Task
		require.NoError(t, w.under(word, page, page).MoveTask(ctx, w.w.org, w.bob, page,
			document.TaskStep{Move: c.kind, Over: w.task(page).Last.ID, Note: "why"}), name)
		require.NotEqual(t, was.Status, w.task(page).Task.Status, "%s: control: it changed the page", name)

		n, err := w.store.Node(ctx, w.w.org, page)
		require.NoError(t, err)
		assert.Equal(t, word.Bot, n.Editor, name)
		v, err := w.store.Version(ctx, w.w.org, page, "", n.Version)
		require.NoError(t, err)
		assert.Contains(t, v.Authors, word.Bot, name)
		require.Len(t, v.On, 1, name)
		assert.Equal(t, w.bob, v.On[0].Owner, name)
		var by string
		require.NoError(t, w.w.pool.QueryRow(ctx,
			`SELECT by_grn FROM cowork_changes WHERE node_id = $1 AND errand_id = $2`, page, e.ID).Scan(&by), name)
		assert.Equal(t, word.Bot, by, name)

		kind, from := w.notice(page, c.by)
		if c.tells != "" {
			assert.Equal(t, []string{c.tells, word.Bot}, []string{kind, from}, name)
		} else {
			assert.NotEqual(t, word.Bot, from, name)
		}

		all := document.Grant{Pages: map[string]bool{page: true}}
		w.stamped(&all, page)
		_, _, err = w.store.TakeBack(ctx, w.w.org, w.ada, page, "", document.TakeBack{Principal: w.bob, Since: before, Grant: all})
		require.NoError(t, err, name)
		require.Equal(t, n.Version, w.version(page), "%s: nothing of it is its owner's", name)
		_, _, err = w.store.TakeBack(ctx, w.w.org, w.ada, page, "", document.TakeBack{Principal: word.Bot, Since: before, Grant: all})
		require.NoError(t, err, name)
		assert.Equal(t, was.Status, w.task(page).Task.Status, "%s: the bot's changes are taken back", name)
	}
}

// stamped gives g the stamp of what may be written on page.
func (w runWorld) stamped(g *document.Grant, page string) {
	w.t.Helper()
	writes, err := w.store.Writes(context.Background(), w.w.org, page, "", false)
	require.NoError(w.t, err)
	g.Stamp = writes.Stamp
}

// TestCoworkErrandWrites_AMoveIsOfTheErrandsTaskAlone holds that a task
// beneath the errand's is moved by nobody's errand but its own, though
// the bot's owner may move it.
func TestCoworkErrandWrites_AMoveIsOfTheErrandsTaskAlone(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-own-task")
	page, _, word := w.taken()
	task := func(assignee string) string {
		t.Helper()
		n, err := w.store.MakeTask(ctx, w.w.org, w.bob, document.TaskDraft{
			Page:     document.NodeDraft{Title: "Under", Parent: page, Given: document.Given{Reach: w.reach(page)}},
			Assignee: assignee, RequestedBy: w.bob,
		})
		require.NoError(t, err)
		return n.ID
	}
	others, own, quills := task(w.ada), task(w.bob), task(w.bob)
	require.NoError(t, w.assign(quills, w.draft(quills, w.quill)))
	for name, id := range map[string]string{"another's": others, "the owner's": own, "another bot's": quills} {
		for _, move := range []cowork.Move{cowork.MoveFinish, cowork.MoveReturn, cowork.MoveWait, cowork.MoveProgress} {
			last := w.task(id).Last.ID
			step := document.TaskStep{Move: move, Over: last, Note: "why"}
			assert.ErrorIs(t, w.under(word, page, id).MoveTask(ctx, w.w.org, w.bob, id, step), document.ErrErrandPage, "%s: %s", name, move)
			assert.Equal(t, last, w.task(id).Last.ID, name)
		}
		require.NoError(t, w.store.MoveTask(ctx, w.w.org, w.bob, id,
			document.TaskStep{Move: cowork.MoveFinish, Over: w.task(id).Last.ID}), "%s: control: its owner may", name)
	}
	_, err := w.under(word, page, own).Comment(ctx, document.CommentsOn{Org: w.w.org, Node: own}, word.Bot,
		document.CommentDraft{Body: "noted"}, document.CommentTelling{Readers: map[string]bool{w.ada: true, w.bob: true}})
	require.NoError(t, err, "control: it is a page of the errand")
	require.NoError(t, w.progress(word, page), "control: the errand's own")
}

// TestCoworkErrandWrites_APageMentionsNobodyNew holds that a page is
// held to what a comment is.
func TestCoworkErrandWrites_APageMentionsNobodyNew(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-mentions")
	page, _, word := w.taken()
	mention := "[@Ada](person:" + w.ada + ")"
	_, err := w.under(word, page, page).CreateNode(ctx, w.w.org, word.Bot, document.NodeDraft{
		Title: "Notes", Parent: page, Body: text("ask " + mention + "\n"), Given: document.Given{Reach: w.reach(page)},
	})
	require.ErrorIs(t, err, document.ErrErrandMention)
	edit := func(body string) error {
		_, _, err := w.under(word, page, page).EditBlocks(ctx, w.w.org, word.Bot, page, "", false,
			[]document.PageEdit{{Blocks: []document.BlockEdit{{Text: text(body)}}}})
		return err
	}
	before := w.version(page)
	require.ErrorIs(t, edit("ask "+mention), document.ErrErrandMention)
	assert.Equal(t, before, w.version(page))
	kind, _ := w.notice(page, w.ada)
	assert.NotEqual(t, "mentioned", kind)

	_, _, err = w.store.EditBlocks(ctx, w.w.org, w.bob, page, "", false, []document.PageEdit{{Blocks: []document.BlockEdit{{Text: text("ask " + mention)}}}})
	require.NoError(t, err, "control: a person mentions whom they like")
	require.NoError(t, edit("noted"), "a page that mentions somebody already is edited")
	require.NoError(t, edit("again "+mention), "and mentions nobody new")
}

// TestCoworkErrandWrites_AnAnswerOfAnotherMomentIsAskedAgain holds that
// what the policy service said stands for who read the pages then.
func TestCoworkErrandWrites_AnAnswerOfAnotherMomentIsAskedAgain(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-stamp")
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	team := grn.New("errand-stamp", "group", "eng")
	require.NoError(t, w.w.orgs.CreateGroup(ctx, org.NewGroup(team, "eng", w.w.org)))
	sales := grn.New("errand-stamp", "group", "sales")
	require.NoError(t, w.w.orgs.CreateGroup(ctx, org.NewGroup(sales, "sales", w.w.org)))
	execSQL(t, w.w.pool, `INSERT INTO group_grants (group_grn, resource_grn, role, granted_by, granted_at) VALUES ($1, $2, 'member', $3, now())`,
		sales.String(), w.w.org.String(), w.ada)
	cy := w.member("cy")
	for name, change := range map[string]func(){
		"a share of the task": func() {
			_, err := w.store.SetShares(ctx, w.w.org, w.ada, page, []document.ShareDraft{{Recipient: cy, Role: document.RoleView, PageOnly: true}}, nil)
			require.NoError(t, err)
		},
		"a share of what was read": func() {
			_, err := w.store.SetShares(ctx, w.w.org, w.ada, under, []document.ShareDraft{{Recipient: cy, Role: document.RoleView}}, nil)
			require.NoError(t, err)
		},
		"a member": func() { w.member("dee") },
		"a role": func() {
			execSQL(t, w.w.pool, `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn = $2`, w.w.org.String(), cy)
		},
		"a member of a team": func() {
			execSQL(t, w.w.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, team.String(), cy)
		},
		"a role of a team": func() {
			execSQL(t, w.w.pool, `INSERT INTO group_grants (group_grn, resource_grn, role, granted_by, granted_at) VALUES ($1, $2, 'member', $3, now())`,
				team.String(), w.w.org.String(), w.ada)
		},
		"another role of a team": func() {
			execSQL(t, w.w.pool, `UPDATE group_grants SET role = 'admin' WHERE group_grn = $1`, sales.String())
		},
		"a bot": func() { w.registered("Hal") },
		"what the policy service has yet to be told": func() {
			execSQL(t, w.w.pool, `INSERT INTO policy_outbox (entity_type, entity_id) SELECT 'Iam::Document', cowork_document_grn(org_grn, id) FROM cowork_nodes WHERE id = $1`, under)
		},
	} {
		t.Run(name, func(t *testing.T) {
			stamp, err := w.store.ErrandStamp(ctx, w.w.org, []string{under, page})
			require.NoError(t, err)
			require.NotEqual(t, document.ErrandUnsettled, stamp)
			write := func(stamp string) error {
				return w.store.Under(document.ErrandWrite{Word: word, Target: page, Asked: document.ErrandAsked{Lets: map[string]bool{under: true}, Stamp: stamp}}).
					MoveTask(ctx, w.w.org, w.bob, page, document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
			}
			require.NoError(t, write(stamp), "control: as it was asked")
			change()
			require.ErrorIs(t, write(stamp), document.ErrErrandReadMore)
			require.NoError(t, w.hear(word), "nobody is asked for it")
			now, err := w.store.ErrandStamp(ctx, w.w.org, []string{under, page})
			require.NoError(t, err)
			if now == document.ErrandUnsettled {
				require.ErrorIs(t, write(now), document.ErrErrandReadMore, "an answer of a service that does not know yet")
				execSQL(t, w.w.pool, `DELETE FROM policy_outbox WHERE entity_type = 'Iam::Document'`)
				return
			}
			require.NoError(t, write(now), "control: asked again")
		})
	}
}
