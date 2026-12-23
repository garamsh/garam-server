package integration_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentdb "github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

// TestCoworkNotices_ACommentsTellPeopleAndBotsBesideThePagesOwn holds
// the shape of the notices of comments (garam ADR-0379): one for each
// comment and whoever it tells, a bot among them, beside the page's own,
// on a page and on a copy, never to the comment's writer.
func TestCoworkNotices_ACommentsTellPeopleAndBotsBesideThePagesOwn(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "commentnotices")
	ada, bob, bot := l.w.owner, l.w.sender, l.bot(t)
	q := documentdb.New(l.w.pool)
	id := func(s string) pgtype.UUID {
		var u pgtype.UUID
		require.NoError(t, u.Scan(s))
		return u
	}
	told := func(who grn.GRN, unread bool) []document.Notice {
		out, err := l.store.Notices(ctx, document.NoticeQuery{Who: who, Max: 10, Unread: unread})
		require.NoError(t, err)
		return out
	}
	kinds := func(ns []document.Notice) []string {
		out := []string{}
		for _, n := range ns {
			out = append(out, string(n.Kind)+" "+n.Comment)
		}
		return out
	}
	l.set(t, ada.String(), l.page.ID, "assignee", bob.String())
	comment, err := say(ctx, l.store, l.w.org, ada.String(), l.page.ID, "what of this")
	require.NoError(t, err)
	tell := func(kind document.NoticeKind, whom ...string) {
		require.NoError(t, q.PutCommentNotices(ctx, documentdb.PutCommentNoticesParams{
			NodeID: id(l.page.ID), CommentID: id(comment.ID), ByGrn: ada.String(), Kind: string(kind), Whom: whom,
		}))
	}

	tell(document.NoticeReplied, ada.String(), bob.String(), bot.String(), grnOf("user", "gone").String())
	assert.Empty(t, told(ada, false), "nobody is told of their own comment")
	assert.Equal(t, []string{"replied " + comment.ID, "assigned "}, kinds(told(bob, false)), "beside the page's own")
	require.Equal(t, []string{"replied " + comment.ID}, kinds(told(bot, false)))
	first := told(bot, false)[0]
	assert.Equal(t, l.page.ID, first.Page)
	assert.Equal(t, l.w.org, first.Org)
	assert.Equal(t, "Plan", first.Title)
	assert.Equal(t, "Ada", first.ByName)

	require.NoError(t, l.store.ReadNotices(ctx, bot, document.NoticesRead{IDs: []string{first.ID, "not one"}}))
	assert.Empty(t, told(bot, true))
	assert.Len(t, told(bob, true), 2, "another's stay unread")
	tell(document.NoticeReplied, bot.String())
	assert.Empty(t, told(bot, true), "told once of one comment")
	tell(document.NoticeMentioned, bot.String())
	require.Equal(t, []string{"mentioned " + comment.ID}, kinds(told(bot, true)), "and anew where it now mentions them")
	assert.NotEqual(t, first.ID, told(bot, true)[0].ID)

	require.NoError(t, q.DeleteCommentNotices(ctx, documentdb.DeleteCommentNoticesParams{CommentID: id(comment.ID), Whom: []string{bot.String()}}))
	assert.Empty(t, told(bot, false))
	assert.Len(t, told(bob, false), 2)
	require.NoError(t, q.DeleteCommentNotices(ctx, documentdb.DeleteCommentNoticesParams{CommentID: id(comment.ID), AllTold: true}))
	assert.Equal(t, []string{"assigned "}, kinds(told(bob, false)))
	assert.Empty(t, told(bob, false)[0].Thread, "a change to the page is of no conversation")

	_, err = l.store.PutCopy(ctx, ada.String(), "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	_, err = l.store.Comment(ctx, onCopy(ada.String(), "n-1"), ada.String(), document.CommentDraft{Body: "look"}, document.CommentTelling{})
	require.NoError(t, err)
	var copied, said pgtype.UUID
	require.NoError(t, l.w.pool.QueryRow(ctx, `SELECT copy_id, id FROM cowork_comments WHERE copy_id IS NOT NULL`).Scan(&copied, &said))
	tellOfCopy := func(by, whom grn.GRN) {
		require.NoError(t, q.PutCommentNotices(ctx, documentdb.PutCommentNoticesParams{
			CopyID: copied, CommentID: said, ByGrn: by.String(), Kind: "mentioned", Whom: []string{whom.String()},
		}))
	}
	tellOfCopy(ada, bob)
	assert.Equal(t, []string{"assigned "}, kinds(told(bob, false)), "a copy not shared with one shows them nothing")
	tellOfCopy(bob, ada)
	require.Len(t, told(ada, false), 1)
	assert.Equal(t, "n-1", told(ada, false)[0].Page, "to its owner a copy is their own page")
	assert.Equal(t, "Diary", told(ada, false)[0].Title)
	assert.Equal(t, told(ada, false)[0].Comment, told(ada, false)[0].Thread)
	assert.True(t, told(ada, false)[0].Org.IsZero())

	// A list of every organization asks for one at a time, and for the
	// copies, which are of none, once.
	of := func(who grn.GRN, org grn.GRN, copies bool) []string {
		ns, err := l.store.Notices(ctx, document.NoticeQuery{Who: who, Max: 10, Org: org, OwnCopies: copies})
		require.NoError(t, err)
		return kinds(ns)
	}
	assert.Equal(t, []string{"assigned "}, of(bob, l.w.org, false))
	assert.Empty(t, of(bob, grnOf("org", "someone-else"), false))
	assert.Empty(t, of(bob, grn.GRN{}, true), "a page's notice is of its organization")
	assert.Len(t, of(ada, grn.GRN{}, true), 1)
	assert.Empty(t, of(ada, l.w.org, false), "a copy's notice is of no organization")
}

// TestCoworkNotices_AReadMarkGoesUpToTheOneNamedAndANewOneIsUnread holds
// the read mark of a person: up to a notice, their own alone, and gone
// from the notice that takes a read one's place.
func TestCoworkNotices_AReadMarkGoesUpToTheOneNamedAndANewOneIsUnread(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "noticeread")
	ada, bob := l.w.owner, l.w.sender
	for _, title := range []string{"One", "Two", "Three"} {
		l.set(t, ada.String(), l.make(t, title, "", "x\n").ID, "assignee", bob.String())
	}
	unread := func() []string {
		ns, err := l.store.Notices(ctx, document.NoticeQuery{Who: bob, Max: 10, Unread: true})
		require.NoError(t, err)
		out := []string{}
		for _, n := range ns {
			out = append(out, n.Title)
		}
		return out
	}
	all, err := l.store.Notices(ctx, document.NoticeQuery{Who: bob, Max: 10})
	require.NoError(t, err)
	require.Equal(t, []string{"Three", "Two", "One"}, unread())
	require.NoError(t, l.store.ReadNotices(ctx, ada, document.NoticesRead{UpTo: all[0].ID}))
	require.Len(t, unread(), 3, "another person's notice marks nothing")
	require.NoError(t, l.store.ReadNotices(ctx, bob, document.NoticesRead{UpTo: all[1].ID}))
	require.Equal(t, []string{"Three"}, unread())
	assert.ErrorIs(t, l.store.ReadNotices(ctx, bob, document.NoticesRead{}), document.ErrNoticesRead)

	l.write(t, ada.String(), all[2].Page, "for [@Bob](person:"+bob.String()+")\n")
	assert.Equal(t, []string{"One", "Three"}, unread(), "a new notice of a page read is unread")
}

// TestCoworkNotices_ACommentTellsWhomItMentionsAndWhoWroteThere holds
// whom a comment tells: a reply everyone else in the conversation once
// each, "mentioned" alone where it is both, on a page and on a copy, and
// that what is no longer said is told no longer.
func TestCoworkNotices_ACommentTellsWhomItMentionsAndWhoWroteThere(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "commenttells")
	ada, bob, bot := l.w.owner, l.w.sender, l.bot(t)
	mention := func(who grn.GRN) string { return "[@x](person:" + who.String() + ")" }
	told := func(who grn.GRN) []string {
		t.Helper()
		ns, err := l.store.Notices(ctx, document.NoticeQuery{Who: who, Max: 20})
		require.NoError(t, err)
		out := []string{}
		for _, n := range ns {
			out = append(out, string(n.Kind)+" "+n.Comment)
		}
		return out
	}
	s := said{t, l.store, onPage(l.w.org, l.page.ID)}
	reply := func(who grn.GRN, thread, body string) string {
		t.Helper()
		return s.add(who.String(), document.CommentDraft{Body: body, Thread: thread}).ID
	}

	first := s.add(ada.String(), document.CommentDraft{Body: "for " + mention(bot) + mention(ada)}).ID
	assert.Equal(t, []string{"mentioned " + first}, told(bot))
	second := reply(bot, first, "done")
	third := reply(bob, first, "thanks "+mention(bot))
	fourth := reply(bob, first, "and again")
	assert.Equal(t, []string{"replied " + fourth, "replied " + third, "replied " + second}, told(ada))
	assert.Equal(t, []string{"replied " + fourth, "mentioned " + third, "mentioned " + first}, told(bot), "one notice of one comment")
	ns, err := l.store.Notices(ctx, document.NoticeQuery{Who: bot, Max: 20})
	require.NoError(t, err)
	for _, n := range ns {
		assert.Equal(t, first, n.Thread, "a reply is in the conversation, and what began it is too")
	}
	assert.Empty(t, told(bob), "nobody is told of their own")

	_, err = l.store.Comment(ctx, s.on, ada.String(), document.CommentDraft{Body: "ok", Thread: first},
		document.CommentTelling{Readers: map[string]bool{bob.String(): false, bot.String(): false}})
	require.NoError(t, err)
	assert.Empty(t, told(bob), "nor who wrote there and may not read the page")
	assert.Len(t, told(bot), 3)

	_, err = s.reword(bob.String(), third, "thanks all")
	require.NoError(t, err)
	assert.Equal(t, "replied "+third, told(bot)[1], "mentioned no more, a reply still tells them")
	_, err = s.reword(ada.String(), first, "for "+mention(bob))
	require.NoError(t, err)
	assert.Equal(t, []string{"replied " + fourth, "replied " + third}, told(bot), "what began a conversation replies to nobody")
	assert.Equal(t, []string{"mentioned " + first}, told(bob))

	require.NoError(t, l.store.DeleteComment(ctx, s.on, bob.String(), fourth, false))
	assert.Equal(t, []string{"replied " + third, "replied " + second}, told(ada), "a deleted reply tells nobody")
	require.NoError(t, l.store.DeleteComment(ctx, s.on, ada.String(), first, false))
	assert.Equal(t, []string{"replied " + third}, told(bot))
	assert.Empty(t, told(bob), "nor does a first one its replies outlive")

	alone := s.add(ada.String(), document.CommentDraft{Body: mention(bob)}).ID
	require.Contains(t, told(bob), "mentioned "+alone)
	_, err = s.reword(ada.String(), alone, "nobody")
	require.NoError(t, err)
	assert.NotContains(t, told(bob), "mentioned "+alone)
	_, err = s.resolve(bob.String(), alone, true)
	require.NoError(t, err)
	assert.Len(t, told(ada), 2, "a resolution tells nobody")

	_, err = l.store.PutCopy(ctx, ada.String(), "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	shared, err := l.store.SetCopyShares(ctx, ada.String(), "n-1", []document.ShareDraft{{Recipient: bob.String(), Role: document.RoleComment}})
	require.NoError(t, err)
	bobs := said{t, l.store, document.CommentsOn{Recipient: bob.String(), Share: shared.Shares[0].ID}}
	asked := bobs.add(bob.String(), document.CommentDraft{Body: mention(ada) + mention(bot)})
	assert.Equal(t, []string{bot.String()}, asked.Unreached, "the copy is not shared with it")
	assert.Equal(t, "mentioned "+asked.ID, told(ada)[0])
	answered := said{t, l.store, onCopy(ada.String(), "n-1")}.add(ada.String(), document.CommentDraft{Body: "yes", Thread: asked.ID})
	assert.Equal(t, "replied "+answered.ID, told(bob)[0])

	assert.Zero(t, countRows(t, l.w.pool, `SELECT (SELECT count(*) FROM org_mail) + (SELECT count(*) FROM registered_bot_mail)`), "no comment is mailed")
	assert.Zero(t, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_wakes`), "nor wakes a bot")
}
