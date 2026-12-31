package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

const saidID = "00000000-0000-4000-8000-00000000face"

// commentCowork keeps what the comment routes ask of the store.
type commentCowork struct {
	*botCowork
	shares map[string]document.CommentsOn
	// wrote are who wrote in the conversation, whom a comment tells.
	wrote    []string
	on       []document.CommentsOn
	drafts   []document.CommentDraft
	changes  []document.CommentChange
	telling  document.CommentTelling
	manages  []bool
	asked    document.CommentQuery
	kept     *int64
	comments document.CommentList
}

func (s *commentCowork) ShareOn(_ context.Context, _, share string) (document.CommentsOn, error) {
	on, ok := s.shares[share]
	if !ok {
		return on, document.ErrUnknownShare
	}
	return on, nil
}

func (s *commentCowork) Comments(_ context.Context, on document.CommentsOn, q document.CommentQuery) (document.CommentList, error) {
	s.on, s.asked = append(s.on, on), q
	return s.comments, nil
}

// told refuses as the store does: a mention that is refused, and then
// whoever it tells and nobody asked about.
func (s *commentCowork) told(who, body string, t document.CommentTelling) (document.Comment, error) {
	mentions := document.NewMentions(who, "", body)
	for _, m := range mentions {
		if err := t.Refused[m]; err != nil {
			return document.Comment{}, err
		}
	}
	var unasked []string
	for _, m := range append(mentions, s.wrote...) {
		if _, ok := t.Readers[m]; !ok {
			unasked = append(unasked, m)
		}
	}
	if len(unasked) > 0 {
		return document.Comment{}, &document.UnaskedReadersError{Who: unasked}
	}
	s.telling = t
	return document.Comment{ID: saidID, Thread: saidID, Author: who, Body: body}, nil
}

func (s *commentCowork) Comment(_ context.Context, on document.CommentsOn, who string, d document.CommentDraft, t document.CommentTelling) (document.Comment, error) {
	c, err := s.told(who, d.Body, t)
	if err == nil {
		s.on, s.drafts = append(s.on, on), append(s.drafts, d)
	}
	return c, err
}

func (s *commentCowork) ChangeComment(_ context.Context, on document.CommentsOn, who, _ string, c document.CommentChange, t document.CommentTelling) (document.Comment, error) {
	s.on, s.changes = append(s.on, on), append(s.changes, c)
	return s.told(who, "", t)
}

func (s *commentCowork) DeleteComment(_ context.Context, on document.CommentsOn, _, _ string, manages bool) error {
	s.on, s.manages = append(s.on, on), append(s.manages, manages)
	return nil
}

func (s *commentCowork) DeleteCopy(_ context.Context, _, _ string, kept *int64) error {
	s.kept = kept
	if kept != nil && *kept != 3 {
		return document.ErrCopyComments
	}
	return nil
}

func newCommentFixture(t *testing.T) (*registrationFixture, *commentCowork, grn.GRN, string) {
	t.Helper()
	f, pages, bot, token := newBotCoworkFixture(t)
	pages.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	store := &commentCowork{botCowork: pages, shares: map[string]document.CommentsOn{}}
	f.server.WithCowork(store)
	f.probe = readsAllBut(f, "")
	return f, store, mustGRN(t, bot.Grn), token
}

type commentCall struct {
	method, path, body string
	ok                 int
}

// commentCalls are the operations on the comments below base, the first
// of which reads.
func commentCalls(base string) []commentCall {
	return []commentCall{
		{"GET", base, "", http.StatusOK},
		{"POST", base, `{"body":"noted"}`, http.StatusCreated},
		{"PATCH", base + "/" + saidID, `{"resolved":true}`, http.StatusOK},
		{"DELETE", base + "/" + saidID, "", http.StatusNoContent},
	}
}

// TestCoworkComments_EachRouteAsksToReadOrToCommentOnThePage holds the
// permission of every route on a page, by its organization and by a
// share, a person's and a bot's: document.comment alone, without
// document.write, comments, and taking the read away takes both.
func TestCoworkComments_EachRouteAsksToReadOrToCommentOnThePage(t *testing.T) {
	f, store, bot, token := newCommentFixture(t)
	store.shares["s-1"] = document.CommentsOn{Org: orgGRNOf(f.slug), Node: liveID}
	reader := userGRNOf("reader-sub")
	// The bot's owner is asked about with it, and may comment.
	f.pairs = true
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentComment}] = true
	page := f.path("/cowork/nodes/" + liveID + "/comments")
	for name, c := range map[string]struct {
		who  grn.GRN
		base string
		bot  bool
	}{
		"a member":            {reader, page, false},
		"a bot":               {bot, page, true},
		"a member by a share": {reader, "/me/cowork/shared/s-1/comments", false},
		"a bot by a share":    {bot, f.path("/registered-bots/" + bot.Identifier + "/cowork/shared/s-1/comments"), true},
	} {
		send := func(call commentCall) int {
			if c.bot {
				return f.bearerDo(t, call.method, call.path, call.body, token).Code
			}
			return f.do(t, call.method, call.path, call.body, f.reader).Code
		}
		calls := commentCalls(c.base)
		f.allowed[permission{c.who, org.ActionDocumentWrite}] = false
		f.allowed[permission{c.who, org.ActionDocumentComment}] = false
		assert.Equal(t, http.StatusOK, send(calls[0]), "%s reads", name)
		for _, call := range calls[1:] {
			assert.Equal(t, http.StatusForbidden, send(call), "%s: %s", name, call.method)
		}
		f.allowed[permission{c.who, org.ActionDocumentComment}] = true
		store.on = nil
		for _, call := range calls {
			assert.Equal(t, call.ok, send(call), "%s: %s", name, call.method)
		}
		require.Len(t, store.on, 4, name)
		for _, on := range store.on {
			assert.Equal(t, document.CommentsOn{Org: orgGRNOf(f.slug), Node: liveID}, on, name)
		}
		f.allowed[permission{c.who, org.ActionDocumentRead}] = false
		written, changed := store.writes, len(store.changes)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, send(calls[2]), "%s: what cannot be read is not answered", name)
		assert.Equal(t, []int{written, changed}, []int{store.writes, len(store.changes)}, "%s: nor is it written or counted", name)
		f.allowed[permission{c.who, org.ActionDocumentComment}] = false
		for _, call := range calls {
			assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, send(call), "%s: %s", name, call.method)
		}
		f.allowed[permission{c.who, org.ActionDocumentRead}] = true
	}
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", "/me/cowork/shared/gone/comments", "", f.reader).Code)
	assert.Empty(t, f.store.mail, "no comment wakes a bot")
}

// TestCoworkComments_WhoManagesThePageDeletesWhatOthersSaid holds who
// deletes another's comment: document.manage on a page, and on a copy
// its owner and no recipient.
func TestCoworkComments_WhoManagesThePageDeletesWhatOthersSaid(t *testing.T) {
	f, store, _, _ := newCommentFixture(t)
	member := userGRNOf("member-sub")
	copied := document.CommentsOn{Recipient: member.String(), Share: "s-2"}
	store.shares["s-2"] = copied
	f.allowed[permission{member, org.ActionDocumentComment}] = true
	remove := func(base string) {
		t.Helper()
		require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", base+"/comments/"+saidID, "", f.member).Code)
	}
	page := f.path("/cowork/nodes/" + liveID)
	remove(page)
	f.allowed[permission{member, org.ActionDocumentManage}] = true
	remove(page)
	remove("/me/cowork/copies/n-1")
	remove("/me/cowork/shared/s-2")
	assert.Equal(t, []bool{false, true, true, false}, store.manages)
	assert.Equal(t, []document.CommentsOn{{Owner: member.String(), Source: "n-1"}, copied}, store.on[2:])
}

// TestCoworkComments_ABotsAreCountedAndItsMentionsAskToSendMessages
// holds what binds a bot: each write counts to its sixty a minute, and
// it mentions someone only where it may send messages, which nothing
// else it says asks.
func TestCoworkComments_ABotsAreCountedAndItsMentionsAskToSendMessages(t *testing.T) {
	f, store, bot, token := newCommentFixture(t)
	other, _ := f.activeBot(t)
	person := userGRNOf("reader-sub")
	f.allowed[permission{bot, org.ActionDocumentComment}] = true
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentComment}] = true
	var asked []policydecision.Question
	send := false
	f.probe = func(q policydecision.Question) bool {
		if q.Action == message.ActionSend {
			asked = append(asked, q)
			return send
		}
		return true
	}
	base := f.path("/cowork/nodes/" + liveID + "/comments")
	for _, call := range commentCalls(base) {
		require.Equal(t, call.ok, f.bearerDo(t, call.method, call.path, call.body, token).Code)
	}
	assert.Equal(t, 3, store.writes, "a read is not counted")
	assert.Empty(t, asked)

	mention := `{"body":"[@a](person:` + person.String() + `) [@b](person:` + other.Grn + `)"}`
	rec := f.bearerDo(t, "POST", base, mention, token)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "iam:message.send")
	require.Len(t, asked, 2)
	assert.Equal(t, bot, asked[0].Resource, "of a person it is asked on the bot itself")
	assert.Equal(t, other.Grn, asked[1].Resource.String())
	send = true
	assert.Equal(t, http.StatusCreated, f.bearerDo(t, "POST", base, mention, token).Code)

	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentComment}] = true
	send = false
	assert.Equal(t, http.StatusCreated, f.do(t, "POST", base, mention, f.member).Code, "a person mentions whom they like")

	store.admits = store.writes
	for _, call := range commentCalls(base)[1:] {
		assert.Equal(t, http.StatusTooManyRequests, f.bearerDo(t, call.method, call.path, call.body, token).Code, call.method)
	}
}

// TestCoworkComments_ADelegatedTokenIsHeldToItsScope holds that a bot
// acting for its owner mentions someone with iam:message.send in its
// token's scope alone, manages with document.manage there alone,
// comments on words with document.read there alone, and is asked about
// with its owner.
func TestCoworkComments_ADelegatedTokenIsHeldToItsScope(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	pages := newBotCowork()
	pages.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	store := &commentCowork{botCowork: pages, shares: map[string]document.CommentsOn{"s1": {Recipient: d.bot.String(), Share: "s1"}}}
	d.f.server.WithCowork(store)
	d.f.grants = func(q policydecision.Question) bool { return true }
	copied := d.f.path("/registered-bots/" + d.slug + "/cowork/shared/s1/comments")
	const words = `{"body":"x","place":{"quote":"words"}}`
	base := d.f.path("/cowork/nodes/" + liveID + "/comments")
	mention := `{"body":"[@a](person:` + userGRNOf("reader-sub").String() + `)"}`
	const read, comment, manage = org.ActionDocumentRead, org.ActionDocumentComment, org.ActionDocumentManage
	for _, c := range []struct {
		call  commentCall
		scope []string
		want  int
	}{
		{commentCall{"POST", base, `{"body":"x"}`, 0}, []string{org.ActionDocumentRead}, http.StatusForbidden},
		{commentCall{"POST", base, `{"body":"x"}`, 0}, []string{comment}, http.StatusCreated},
		{commentCall{"POST", base, words, 0}, []string{comment}, http.StatusForbidden},
		{commentCall{"POST", base, words, 0}, []string{read, comment}, http.StatusCreated},
		{commentCall{"POST", copied, `{"body":"x"}`, 0}, []string{comment}, http.StatusCreated},
		{commentCall{"POST", copied, words, 0}, []string{comment}, http.StatusForbidden},
		{commentCall{"POST", copied, words, 0}, []string{read, comment}, http.StatusCreated},
		{commentCall{"POST", base, mention, 0}, []string{comment}, http.StatusForbidden},
		{commentCall{"POST", base, mention, 0}, []string{comment, message.ActionSend}, http.StatusCreated},
		{commentCall{"PATCH", base + "/" + saidID, `{"resolved":true}`, 0}, []string{comment}, http.StatusForbidden},
		{commentCall{"PATCH", base + "/" + saidID, `{"body":"y"}`, 0}, []string{comment}, http.StatusForbidden},
		{commentCall{"PATCH", base + "/" + saidID, `{"resolved":true}`, 0}, []string{read}, http.StatusForbidden},
		{commentCall{"PATCH", base + "/" + saidID, `{"resolved":true}`, 0}, []string{read, comment}, http.StatusOK},
		{commentCall{"DELETE", base + "/" + saidID, "", 0}, []string{comment}, http.StatusNoContent},
		{commentCall{"DELETE", base + "/" + saidID, "", 0}, []string{comment, manage}, http.StatusNoContent},
	} {
		rec := d.send(t, c.call.method, c.call.path, c.call.body, d.issueFor(t, d.bot, c.scope...), d.proving)
		assert.Equal(t, c.want, rec.Code, "%s %v: %s", c.call.method, c.scope, rec.Body.String())
	}
	assert.Equal(t, []bool{false, true}, store.manages)
	assert.Len(t, store.changes, 1, "what is refused is not written")
	assert.Len(t, store.drafts, 5, "nor is a comment on words the token may not read")
	var sends int
	for _, q := range *d.asked {
		if q.Action == message.ActionSend {
			sends++
			assert.Equal(t, userGRNOf("member-sub"), q.Subject)
			assert.Equal(t, d.bot, q.Actor)
		}
	}
	assert.Equal(t, 1, sends)
}

// TestCoworkComments_WhomACommentTellsIsAskedAsEachReads holds who is
// asked whether they read the page: a person alone, a registered bot
// with its owner, and nobody who is neither or is no longer active.
func TestCoworkComments_WhomACommentTellsIsAskedAsEachReads(t *testing.T) {
	f, store, bot, _ := newCommentFixture(t)
	reader, member := userGRNOf("reader-sub"), userGRNOf("member-sub")
	f.allowed[permission{member, org.ActionDocumentComment}] = true
	off := f.request(t, offerBody).Grn
	store.wrote = []string{reader.String(), bot.String(), off, "grn:acme/iam/group/eng", "nobody"}
	var asked []policydecision.Question
	f.probe = func(q policydecision.Question) bool {
		asked = append(asked, q)
		return q.Subject != reader
	}
	rec := f.do(t, "POST", f.path("/cowork/nodes/"+liveID+"/comments"), `{"body":"noted","thread":"`+saidID+`"}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, map[string]bool{reader.String(): false, bot.String(): true, off: false, store.wrote[3]: false, "nobody": false}, store.telling.Readers)
	page := docGRN(f.slug, liveID)
	assert.Equal(t, []policydecision.Question{
		{Subject: reader, Action: org.ActionDocumentRead, Resource: page, Probe: true},
		{Subject: member, Actor: bot, Action: org.ActionDocumentRead, Resource: page, Probe: true},
	}, asked)
}

func docGRN(slug, id string) grn.GRN { return grn.New(slug, "document", id) }

// TestCoworkComments_TheAnswersAreThoseADesktopReads holds the wire: a
// list that has no conversation says so with an empty one, a place that
// is lost keeps its quote alone, and what is refused has its code.
func TestCoworkComments_TheAnswersAreThoseADesktopReads(t *testing.T) {
	f, store, _, _ := newCommentFixture(t)
	base := "/me/cowork/copies/n-1/comments"
	list := func(query string) string {
		rec := f.do(t, "GET", base+query, "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	store.comments = document.CommentList{Version: 4, Revision: 2}
	assert.JSONEq(t, `{"comments":[],"threads":[],"version":4,"revision":2}`, list(""))
	store.comments.Threads = []document.Thread{
		{First: document.Comment{ID: "a"}, Count: 1, Place: &document.PlaceNow{Quote: "words", Span: &cowork.Span{Start: 0, End: 5}, Block: "1:2"}},
		{First: document.Comment{ID: "b", Deleted: true}, Count: 2, Place: &document.PlaceNow{Quote: "gone"}},
		{First: document.Comment{ID: "c"}, Count: 1},
	}
	rec := f.do(t, "GET", base+"?thread=a&resolved=true", "", f.member)
	got := decodeBody[apigen.CoworkCommentList](t, rec)
	require.Len(t, *got.Threads, 3)
	start, end, block := 0, 5, "1:2"
	assert.Equal(t, &apigen.CoworkPlace{Quote: "words", Start: &start, End: &end, Block: &block}, (*got.Threads)[0].Place)
	assert.Equal(t, &apigen.CoworkPlace{Quote: "gone"}, (*got.Threads)[1].Place)
	assert.True(t, *(*got.Threads)[1].First.Deleted)
	assert.Nil(t, (*got.Threads)[2].Place)
	assert.Equal(t, "a", store.asked.Thread)
	assert.True(t, store.asked.Resolved)

	rec = f.do(t, "POST", base, `{"body":"x","place":{"quote":"q","before":"b","after":"a","block":"1:2","at":3,"version":7}}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	at := 3
	assert.Equal(t, &document.PlaceDraft{Quote: cowork.Quote{Text: "q", Before: "b", After: "a"}, Block: "1:2", At: &at, Version: 7}, store.drafts[0].Place)

	require.Equal(t, http.StatusConflict, f.do(t, "DELETE", "/me/cowork/copies/n-1?commentsRevision=2", "", f.member).Code)
	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/cowork/copies/n-1?commentsRevision=3", "", f.member).Code)
	require.Equal(t, http.StatusNoContent, f.do(t, "DELETE", "/me/cowork/copies/n-1", "", f.member).Code)
	assert.Nil(t, store.kept, "a desktop from before counts none")
}
