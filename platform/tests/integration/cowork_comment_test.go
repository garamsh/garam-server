package integration_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

func onPage(org grn.GRN, id string) document.CommentsOn {
	return document.CommentsOn{Org: org, Node: id}
}

func onCopy(owner, source string) document.CommentsOn {
	return document.CommentsOn{Owner: owner, Source: source}
}

// openThreads asks for the first page of the open conversations.
var openThreads = document.CommentQuery{Page: listfilter.Page{Size: document.ThreadsPerPage}}

// onWords begins a conversation on words a body holds once.
func onWords(body, words string) document.CommentDraft {
	return document.CommentDraft{Body: body, Place: &document.PlaceDraft{Quote: cowork.Quote{Text: words}}}
}

// toEveryone writes a comment where whoever it tells may read the page.
func toEveryone(write func(document.CommentTelling) (document.Comment, error)) (document.Comment, error) {
	c, err := write(document.CommentTelling{})
	var unasked *document.UnaskedReadersError
	if !errors.As(err, &unasked) {
		return c, err
	}
	t := document.CommentTelling{Readers: map[string]bool{}}
	for _, who := range unasked.Who {
		t.Readers[who] = true
	}
	return write(t)
}

func say(ctx context.Context, s *documentpg.Store, org grn.GRN, who, page, body string) (document.Comment, error) {
	return s.Comment(ctx, onPage(org, page), who, document.CommentDraft{Body: body}, document.CommentTelling{})
}

func sayShared(ctx context.Context, s *documentpg.Store, recipient, share, body string) (document.Comment, error) {
	on, err := s.ShareOn(ctx, recipient, share)
	if err != nil {
		return document.Comment{}, err
	}
	return s.Comment(ctx, on, recipient, document.CommentDraft{Body: body}, document.CommentTelling{})
}

// onComment runs fn on the latest comment of a page, if it has one.
func (l liveWorld) onComment(ctx context.Context, page string, fn func(on document.CommentsOn, id string) error) error {
	on := onPage(l.w.org, page)
	held, err := l.store.Comments(ctx, on, openThreads)
	if err != nil || len(held.Threads) == 0 {
		return err
	}
	return fn(on, held.Threads[0].First.ID)
}

// said is a page or a copy as its comments' tests read it.
type said struct {
	t     *testing.T
	store *documentpg.Store
	on    document.CommentsOn
}

func (s said) list(q document.CommentQuery) document.CommentList {
	s.t.Helper()
	out, err := s.store.Comments(context.Background(), s.on, q)
	require.NoError(s.t, err)
	return out
}

func (s said) add(who string, d document.CommentDraft) document.Comment {
	s.t.Helper()
	c, err := toEveryone(func(t document.CommentTelling) (document.Comment, error) {
		return s.store.Comment(context.Background(), s.on, who, d, t)
	})
	require.NoError(s.t, err)
	return c
}

func (s said) refuses(want error, who string, d document.CommentDraft) {
	s.t.Helper()
	_, err := s.store.Comment(context.Background(), s.on, who, d, document.CommentTelling{})
	require.ErrorIs(s.t, err, want)
}

func (s said) resolve(who, id string, on bool) (document.Comment, error) {
	return s.store.ChangeComment(context.Background(), s.on, who, id, document.CommentChange{Resolved: &on}, document.CommentTelling{})
}

func (s said) reword(who, id, body string) (document.Comment, error) {
	return toEveryone(func(t document.CommentTelling) (document.Comment, error) {
		return s.store.ChangeComment(context.Background(), s.on, who, id, document.CommentChange{Body: &body}, t)
	})
}

// words are what the body holds where the only conversation stands, and
// '-' where its place is lost.
func (s said) words(body string) string {
	s.t.Helper()
	threads := s.list(openThreads).Threads
	require.Len(s.t, threads, 1)
	require.NotNil(s.t, threads[0].Place)
	span := threads[0].Place.Span
	if span == nil {
		return "-"
	}
	return body[span.Start:span.End]
}

// TestCoworkComments_AConversationIsFollowedThroughEveryKindOfEdit
// follows one on some words through what is typed before, in and at each
// side of them, a bot's rewrite of the whole text, a fold, a revert, a
// take-back and their deletion.
func TestCoworkComments_AConversationIsFollowedThroughEveryKindOfEdit(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "followed")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	loa := grnOf("bot", "followed-loa").String()
	began := l.write(t, ada, id, "# Plan\nship the small boat on friday\nthe end\n")
	s := said{t, l.store, onPage(l.w.org, id)}
	s.add(bob, onWords("which one?", "small boat"))
	now := func() string { return s.words(l.read(t, id).Body) }
	require.Equal(t, "small boat", now())

	doc := l.editor(t)
	typed := func(at int, insert string, remove int) {
		t.Helper()
		update, err := doc.Edit([]document.Op{{Retain: at}, {Delete: remove}, {Insert: insert}})
		require.NoError(t, err)
		_, err = l.store.PushLive(ctx, l.w.org, ada, id, update)
		require.NoError(t, err)
	}
	at := func(words string) int { return strings.Index(l.read(t, id).Body, words) }
	typed(0, "intro\n", 0)
	assert.Equal(t, "small boat", now(), "typed before them")
	typed(at("small"), "very ", 0)
	assert.Equal(t, "small boat", now(), "typed at their start")
	typed(at("boat")+len("boat"), "s", 0)
	assert.Equal(t, "small boat", now(), "typed at their end")
	typed(at("boat"), "red ", 0)
	assert.Equal(t, "small red boat", now(), "typed inside them")
	edited := l.read(t, id).Version

	n := l.write(t, loa, id, "intro\n\nWritten anew by a bot.\nship the very small red boats on monday\nthe end\n")
	assert.Equal(t, "small red boat", s.words(n.Body), "a bot wrote the whole text")
	block := s.list(openThreads).Threads[0].Place.Block
	assert.Equal(t, l.blockIDs(t, id)["ship the very small red boats on monday"], block)

	l.age(t, id, time.Hour)
	_, err := l.store.JoinLive(ctx, l.w.org, id)
	require.NoError(t, err)
	require.Zero(t, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_live_updates u JOIN cowork_live_states s USING (node_id)
		WHERE node_id = $1 AND u.revision > s.revision`, id), "the updates are folded")
	assert.Equal(t, "small red boat", now(), "folded")

	l.write(t, bob, id, "intro\n")
	assert.Equal(t, "-", now(), "the words were deleted")
	assert.Equal(t, "small boat", s.list(openThreads).Threads[0].Place.Quote, "their quote stays")

	_, err = l.revert(t, ada, id, document.Revert{Version: began.Version})
	require.NoError(t, err)
	assert.Equal(t, "small boat", now(), "a revert brought them back")
	require.Less(t, began.Version, edited)

	since := l.read(t, id).Version
	l.age(t, id, time.Hour)
	l.write(t, bob, id, "# Plan\nthe end\n")
	assert.Equal(t, "-", now())
	_, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: bob, Since: since})
	require.NoError(t, err)
	assert.Equal(t, "small boat", now(), "a take-back brought them back")

	// It was kept anew where it was found, and is followed from there.
	doc = l.editor(t)
	typed(at("boat"), "blue ", 0)
	assert.Equal(t, "small blue boat", now(), "typed inside them once they were back")
}

// TestCoworkComments_TheSameWordsAreNeverPickedBetween holds that words
// that stand more than once with the same text on both sides take what
// says which: where they start in the version shown, or their block.
func TestCoworkComments_TheSameWordsAreNeverPickedBetween(t *testing.T) {
	l := newLiveWorld(t, "repeated")
	ada, id := l.w.owner.String(), l.page.ID
	const line = "the very same line of the very same length in this list\n"
	shown := l.write(t, ada, id, "a\n"+line+line+line+line+"b\n")
	third := len("a\n") + 2*len(line) + len("the ")
	l.write(t, ada, id, "first\na\n"+line+line+line+line+"b\n")
	s := said{t, l.store, onPage(l.w.org, id)}
	draft := func(at *int, version int, block string) document.CommentDraft {
		d := onWords("this one", "very same line")
		d.Place.At, d.Place.Version, d.Place.Block = at, version, block
		return d
	}
	s.refuses(cowork.ErrPlaceRepeated, ada, draft(nil, 0, ""))
	s.refuses(cowork.ErrPlaceRepeated, ada, draft(new(third+1), shown.Version, ""))
	s.refuses(cowork.ErrPlaceGone, ada, draft(nil, 0, "1:1"))

	start := func(c document.Comment) int {
		t.Helper()
		got := s.list(document.CommentQuery{Thread: c.ID, Page: openThreads.Page}).Threads
		require.Len(t, got, 1)
		require.NotNil(t, got[0].Place.Span)
		return got[0].Place.Span.Start
	}
	assert.Equal(t, third+len("first\n"), start(s.add(ada, draft(&third, shown.Version, ""))), "the one that was shown")
	_, blocks, err := l.store.Blocks(context.Background(), l.w.org, id, "")
	require.NoError(t, err)
	second := len("first\na\n") + len(line) + len("the ")
	assert.Equal(t, second, start(s.add(ada, draft(nil, 0, blocks[3].ID))), "the one in the block")

	// The one shown is deleted: the ones left are not it.
	l.write(t, ada, id, "first\na\n"+line+line+"b\n")
	l.write(t, ada, id, "first\na\nb\n")
	l.write(t, ada, id, "first\na\nb\n"+line+line)
	s.refuses(cowork.ErrPlaceGone, ada, draft(&third, shown.Version, ""))
}

// TestCoworkComments_CommentingChangesNothingOfThePage holds that a
// page's version, body and history stay as they were, and that its
// comments' revision moves with each change and not with a read.
func TestCoworkComments_CommentingChangesNothingOfThePage(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "untouched")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	was, versions := l.read(t, id), l.versions(t, id)
	s := said{t, l.store, onPage(l.w.org, id)}
	empty := s.list(openThreads)
	assert.NotNil(t, empty.Threads)
	assert.Equal(t, document.CommentList{Comments: []document.Comment{}, Threads: []document.Thread{}, Version: was.Version}, empty)

	first := s.add(bob, onWords("hm", "two"))
	reply := s.add(ada, document.CommentDraft{Body: "yes?", Thread: first.ID})
	_, err := s.reword(ada, reply.ID, "yes.")
	require.NoError(t, err)
	_, err = s.resolve(ada, first.ID, true)
	require.NoError(t, err)
	_, err = s.resolve(bob, first.ID, true)
	require.NoError(t, err)
	_, err = s.resolve(bob, first.ID, false)
	require.NoError(t, err)
	require.NoError(t, l.store.DeleteComment(ctx, s.on, ada, reply.ID, false))
	got := s.list(openThreads)
	assert.EqualValues(t, 6, got.Revision, "each change once, and none for what was so already")
	assert.Equal(t, got, s.list(openThreads))
	state, err := l.store.CommentsStates(ctx, l.w.org, []string{id})
	require.NoError(t, err)
	assert.Equal(t, map[string]document.CommentsState{id: {Open: 1, Revision: 6}}, state)

	is := l.read(t, id)
	assert.Equal(t, was, is)
	assert.Equal(t, versions, l.versions(t, id))
	countedBytes(t, l, "after the comments")
}

// TestCoworkComments_AConversationIsSaidInResolvedAndDeleted holds the
// rules of a conversation: one level of replies, none in a resolved one,
// whose words are whose, and what a deletion leaves.
func TestCoworkComments_AConversationIsSaidInResolvedAndDeleted(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "threads")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	s := said{t, l.store, onPage(l.w.org, id)}
	first := s.add(bob, onWords("a question", "two"))
	assert.Equal(t, first.ID, first.Thread)
	about := s.add(ada, document.CommentDraft{Body: "of the page"})
	reply := s.add(ada, document.CommentDraft{Body: "an answer", Thread: first.ID})
	s.refuses(document.ErrUnknownComment, bob, document.CommentDraft{Body: "x", Thread: reply.ID})
	s.refuses(document.ErrUnknownComment, bob, document.CommentDraft{Body: "x", Thread: id})
	s.refuses(cowork.ErrPlace, bob, document.CommentDraft{Body: "x", Thread: first.ID, Place: onWords("", "two").Place})
	s.refuses(cowork.ErrComment, bob, document.CommentDraft{Body: " "})

	list := s.list(openThreads)
	require.Len(t, list.Threads, 2)
	assert.Equal(t, []string{first.ID, about.ID}, []string{list.Threads[0].First.ID, list.Threads[1].First.ID}, "the last said in first")
	assert.Equal(t, 2, list.Threads[0].Count)
	assert.Nil(t, list.Threads[1].Place)
	require.Len(t, list.Comments, 3)
	assert.Equal(t, "a question", list.Comments[0].Body, "the oldest first")
	one := s.list(document.CommentQuery{Thread: first.ID, Page: openThreads.Page})
	assert.Len(t, one.Threads, 1)
	assert.Len(t, one.Comments, 2)
	small := document.CommentQuery{Page: listfilter.Page{Size: 1}}
	page := s.list(small)
	require.Len(t, page.Threads, 1)
	require.NotNil(t, page.Next)
	var err error
	small.Page, err = listfilter.ParsePage(new(int32(1)), page.Next, document.ThreadsPerPage)
	require.NoError(t, err)
	page = s.list(small)
	require.Len(t, page.Threads, 1)
	assert.Equal(t, about.ID, page.Threads[0].First.ID)
	assert.Empty(t, page.Comments)
	assert.NotNil(t, page.Comments)
	assert.Nil(t, page.Next)

	_, err = s.reword(ada, first.ID, "not mine")
	require.ErrorIs(t, err, document.ErrCommentAuthor)
	edited, err := s.reword(bob, first.ID, "a better question")
	require.NoError(t, err)
	assert.NotNil(t, edited.EditedAt)
	_, err = s.resolve(ada, reply.ID, true)
	require.ErrorIs(t, err, document.ErrNotThread)
	resolved, err := s.resolve(ada, first.ID, true)
	require.NoError(t, err)
	require.NotNil(t, resolved.Resolved)
	assert.Equal(t, "Ada", resolved.Resolved.Name)
	s.refuses(document.ErrThreadResolved, bob, document.CommentDraft{Body: "still", Thread: first.ID})
	assert.Len(t, s.list(openThreads).Threads, 1)
	done := openThreads
	done.Resolved = true
	held := s.list(done).Threads
	require.Len(t, held, 1)
	assert.Equal(t, "two", held[0].Place.Quote)
	assert.Equal(t, ada, held[0].First.Resolved.By)
	_, err = s.resolve(bob, first.ID, false)
	require.NoError(t, err)

	require.ErrorIs(t, l.store.DeleteComment(ctx, s.on, ada, first.ID, false), document.ErrCommentAuthor)
	require.NoError(t, l.store.DeleteComment(ctx, s.on, ada, first.ID, true), "whoever manages the page")
	left := s.list(document.CommentQuery{Thread: first.ID, Page: openThreads.Page})
	require.Len(t, left.Threads, 1)
	assert.True(t, left.Threads[0].First.Deleted)
	assert.Empty(t, left.Threads[0].First.Body)
	assert.Equal(t, 2, left.Threads[0].Count)
	assert.Equal(t, "two", l.read(t, id).Body[left.Threads[0].Place.Span.Start:left.Threads[0].Place.Span.End])
	_, err = s.reword(bob, first.ID, "back")
	require.ErrorIs(t, err, document.ErrCommentAuthor)
	require.ErrorIs(t, l.store.DeleteComment(ctx, s.on, bob, first.ID, false), document.ErrUnknownComment)
	require.NoError(t, l.store.DeleteComment(ctx, s.on, ada, reply.ID, false))
	_, err = l.store.Comments(ctx, s.on, document.CommentQuery{Thread: first.ID, Page: openThreads.Page})
	require.ErrorIs(t, err, document.ErrUnknownComment, "the last comment ended it")

	other := l.make(t, "Other", "", "two\n")
	err = l.store.DeleteComment(ctx, onPage(l.w.org, other.ID), ada, about.ID, true)
	require.ErrorIs(t, err, document.ErrUnknownComment, "a comment of another page")
	_, err = l.store.Comments(ctx, onPage(l.w.org, other.ID), document.CommentQuery{Thread: about.ID, Page: openThreads.Page})
	require.ErrorIs(t, err, document.ErrUnknownComment)
}

// TestCoworkComments_APageHoldsSoManyConversations holds the two limits,
// at a reopening too.
func TestCoworkComments_APageHoldsSoManyConversations(t *testing.T) {
	l := newLiveWorld(t, "limits")
	ada, id := l.w.owner.String(), l.page.ID
	s := said{t, l.store, onPage(l.w.org, id)}
	first := s.add(ada, document.CommentDraft{Body: "one"})
	// Rows as an unsealed store holds them, which the store reads.
	l.exec(t, `INSERT INTO cowork_comments (id, node_id, thread_id, author_grn, body)
		SELECT gen_random_uuid(), $1::uuid, $2::uuid, $3, 'r' FROM generate_series(2, $4::int)`, id, first.ID, ada, cowork.MaxThreadComments-1)
	s.add(ada, document.CommentDraft{Body: "the last", Thread: first.ID})
	s.refuses(document.ErrThreads, ada, document.CommentDraft{Body: "one more", Thread: first.ID})
	_, err := s.resolve(ada, first.ID, true)
	require.NoError(t, err)
	l.exec(t, `INSERT INTO cowork_comments (id, node_id, thread_id, author_grn, body)
		SELECT i, $1::uuid, i, $2, 'r' FROM (SELECT gen_random_uuid() AS i FROM generate_series(1, $3::int)) g`, id, ada, cowork.MaxThreads)
	s.refuses(document.ErrThreads, ada, document.CommentDraft{Body: "one more"})
	_, err = s.resolve(ada, first.ID, false)
	require.ErrorIs(t, err, document.ErrThreads)
	assert.Len(t, s.list(openThreads).Threads, document.ThreadsPerPage)
}

// TestCoworkComments_WhoeverAWriteTellsWasAskedAbout holds that a write
// says whom it tells and nobody asked about, writes nothing then, and
// names the ones it did not tell.
func TestCoworkComments_WhoeverAWriteTellsWasAskedAbout(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "asked")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	eve := grnOf("user", "asked-eve").String()
	s := said{t, l.store, onPage(l.w.org, id)}
	mention := func(who ...string) string {
		out := "look"
		for _, w := range who {
			out += " [@x](person:" + w + ")"
		}
		return out
	}
	unasked := func(err error) []string {
		t.Helper()
		var u *document.UnaskedReadersError
		require.True(t, errors.As(err, &u), "%v", err)
		return u.Who
	}
	_, err := l.store.Comment(ctx, s.on, ada, document.CommentDraft{Body: mention(bob, eve, ada)}, document.CommentTelling{})
	assert.Equal(t, []string{bob, eve}, unasked(err), "never the writer")
	assert.Empty(t, s.list(openThreads).Threads, "nothing was written")
	readers := document.CommentTelling{Readers: map[string]bool{bob: true, eve: false}}
	first, err := l.store.Comment(ctx, s.on, ada, document.CommentDraft{Body: mention(bob, eve, ada)}, readers)
	require.NoError(t, err)
	assert.Equal(t, []string{eve}, first.Unreached)
	assert.Nil(t, s.list(openThreads).Comments[0].Unreached, "it is kept nowhere")

	_, err = l.store.Comment(ctx, s.on, bob, document.CommentDraft{Body: "answered", Thread: first.ID}, document.CommentTelling{})
	assert.Equal(t, []string{ada}, unasked(err), "a reply tells who wrote there")

	// A mention the writer may not make is refused where it is new.
	refused := errors.New("no messages")
	readers.Refused = map[string]error{bob: refused, eve: refused}
	same := document.CommentChange{Body: new(mention(bob, eve) + "!")}
	changed, err := l.store.ChangeComment(ctx, s.on, ada, first.ID, same, readers)
	require.NoError(t, err)
	assert.Empty(t, changed.Unreached)
	_, err = l.store.Comment(ctx, s.on, ada, document.CommentDraft{Body: mention(bob)}, readers)
	require.ErrorIs(t, err, refused)
	plain, err := l.store.Comment(ctx, s.on, ada, document.CommentDraft{Body: "none"}, readers)
	require.NoError(t, err)
	_, err = l.store.ChangeComment(ctx, s.on, ada, plain.ID, document.CommentChange{Body: new(mention(eve))}, readers)
	require.ErrorIs(t, err, refused)

	many := make([]string, 0, document.MaxMentions+1)
	readers = document.CommentTelling{Readers: map[string]bool{}}
	for i := range document.MaxMentions + 1 {
		many = append(many, grnOf("user", "a"+strconv.Itoa(i)).String())
		readers.Readers[many[i]] = true
	}
	told, err := l.store.Comment(ctx, s.on, ada, document.CommentDraft{Body: mention(many...)}, readers)
	require.NoError(t, err)
	assert.Equal(t, many[document.MaxMentions:], told.Unreached)
}

// countedCopies holds that each of the owner's n copies counts the bytes
// it and its comments hold.
func countedCopies(t *testing.T, l liveWorld, n int) {
	t.Helper()
	assert.Equal(t, n, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_copies c WHERE owner_grn = $1 AND size = octet_length(name_sealed) + octet_length(body_sealed)
		+ (SELECT coalesce(sum(octet_length(body_sealed) + coalesce(octet_length(place), 0)), 0) FROM cowork_comments WHERE copy_id = c.id)`, l.w.owner.String()))
}

// TestCoworkComments_ACopyCarriesItsConversationsAndGoesWithNoneUnread
// holds that every write of a copy's body carries the places on it, that
// its size counts them, that a recipient whose share is gone reaches
// nothing, and that it is deleted only over the comments its owner kept.
func TestCoworkComments_ACopyCarriesItsConversationsAndGoesWithNoneUnread(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "copied")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	made, err := l.store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "봄 🌸 small boat\n"})
	require.NoError(t, err)
	mine := said{t, l.store, onCopy(ada, "n-1")}
	empty := mine.list(openThreads)
	assert.Equal(t, document.CommentList{Comments: []document.Comment{}, Threads: []document.Thread{}, Version: 1}, empty)
	shared, err := l.store.SetCopyShares(ctx, ada, "n-1", []document.ShareDraft{{Recipient: bob, Role: document.RoleEdit}})
	require.NoError(t, err)
	bobs := said{t, l.store, document.CommentsOn{Recipient: bob, Share: shared.Shares[0].ID}}

	at := 5
	draft := onWords("which?", "small boat")
	draft.Place.At, draft.Place.Version = &at, made.Version
	first := bobs.add(bob, draft)
	place := func() *document.PlaceNow {
		got := mine.list(openThreads).Threads
		require.Len(t, got, 1)
		return got[0].Place
	}
	assert.Equal(t, &cowork.Span{Start: 5, End: 15}, place().Span)
	assert.Empty(t, place().Block, "a copy has no blocks")
	mine.refuses(cowork.ErrPlaceGone, ada, document.CommentDraft{Body: "x", Place: &document.PlaceDraft{Quote: cowork.Quote{Text: "small"}, Block: "first"}})

	_, err = l.store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "봄 🌸🌸 small red boat\n", Version: 1})
	require.NoError(t, err)
	assert.Equal(t, &cowork.Span{Start: 7, End: 21}, place().Span)
	_, err = l.store.ChangeShared(ctx, bob, shared.Shares[0].ID, "a small red boat\n", 2)
	require.NoError(t, err)
	assert.Equal(t, &cowork.Span{Start: 2, End: 16}, place().Span)
	size := func() {
		t.Helper()
		countedCopies(t, l, 1)
	}
	size()

	kept := mine.list(openThreads).Revision
	reply := mine.add(ada, document.CommentDraft{Body: "that [@Eve](person:grn:root/iam/user/eve) [@Bob](person:" + bob + ")", Thread: first.ID})
	assert.Equal(t, []string{"grn:root/iam/user/eve"}, reply.Unreached, "a copy's readers are asked of nobody")
	size()
	require.ErrorIs(t, l.store.DeleteCopy(ctx, ada, "n-1", &kept), document.ErrCopyComments)
	held, err := l.store.Copy(ctx, ada, "n-1")
	require.NoError(t, err)
	assert.Len(t, held.Comments, 2, "nothing was deleted")
	assert.Equal(t, document.CommentsState{Open: 1, Revision: kept + 1}, held.Said)

	require.ErrorIs(t, l.store.DeleteComment(ctx, bobs.on, bob, reply.ID, false), document.ErrCommentAuthor)
	_, err = l.store.SetCopyShares(ctx, ada, "n-1", nil)
	require.NoError(t, err)
	bobs.refuses(document.ErrUnknownShare, bob, document.CommentDraft{Body: "still here"})
	_, err = l.store.Comments(ctx, bobs.on, openThreads)
	require.ErrorIs(t, err, document.ErrUnknownShare)
	kept = mine.list(openThreads).Revision
	require.NoError(t, l.store.DeleteCopy(ctx, ada, "n-1", &kept))
	require.ErrorIs(t, l.store.DeleteCopy(ctx, ada, "n-1", nil), document.ErrUnknownCopy)
	assert.Zero(t, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_comments WHERE id = $1`, first.ID))
}
