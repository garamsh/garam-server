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
	comment, err := l.store.CommentNode(ctx, l.w.org, ada.String(), l.page.ID, "what of this")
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

	_, err = l.store.PutCopy(ctx, ada.String(), "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	_, err = l.store.CommentCopy(ctx, ada.String(), "n-1", "look")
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
	assert.True(t, told(ada, false)[0].Org.IsZero())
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
