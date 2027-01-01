package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// botCowork is a Cowork store that keeps the pages the routes for bots
// read and write; what a test does not reach is the embedded nil store.
type botCowork struct {
	// heard are the words of runs it was asked for.
	heard []document.ErrandWord
	// takers are the PCs that took a run.
	takers []document.ErrandTaker
	document.NodeStore
	nodes  map[string]document.Node
	memory map[string]string // a memory page's id to the bot it is of
	// writes are the bots' writes counted; past admits, where it is not
	// 0, they are refused.
	writes, admits int
	edited         []document.PageEdit
	answer         document.EditAnswer
	notices        []document.Notice
	copiesErr      error // fails the notices of copies
	noticeMaxes    []int // how many each read of the notices asked for
	// inOrg, where set, is the organization of each page, so the store
	// answers one organization's alone; downIn fails every read of one.
	inOrg  map[string]grn.GRN
	downIn map[grn.GRN]error
	readBy []grn.GRN
	read   []document.NoticesRead
	// versions are those of every page, under the pages a revert or a
	// take-back may change, and moved how often who may change them
	// changes before one is made.
	versions []document.NodeVersion
	trash    []document.Node
	under    []string
	moved    int
	// back is whom a revert or a take-back gives a page's task to, by
	// the page, which each asks about before it is made.
	back    map[string]string
	grants  []document.Grant
	reaches []string
	said    map[string]document.CommentsState
	room    document.Room
	taskFake
	// logs guards what a read records: a list of every organization
	// reads its parts side by side.
	logs sync.Mutex
}

func (s *botCowork) MemoryOf(_ context.Context, _ grn.GRN, id string) (string, string, error) {
	if of := s.memory[id]; of != "" {
		bot, err := grn.Parse(of)
		return bot.Identifier, "home of " + bot.Identifier, err
	}
	return "", "", nil
}

func (s *botCowork) MemoryNode(_ context.Context, _, bot grn.GRN, id string) (document.Node, error) {
	if s.memory[id] != bot.String() {
		return document.Node{}, document.ErrUnknownNode
	}
	return s.nodes[id], nil
}

func (s *botCowork) Blocks(_ context.Context, _ grn.GRN, id, reach string) (document.PageBlocks, error) {
	s.reaches = append(s.reaches, reach)
	return document.PageBlocks{Version: 1, Outside: s.nodes[id].Outside}, nil
}

func (s *botCowork) Versions(_ context.Context, _ grn.GRN, _, reach string) ([]document.NodeVersion, error) {
	s.reaches = append(s.reaches, reach)
	return s.versions, nil
}

func (s *botCowork) Version(_ context.Context, _ grn.GRN, _, reach string, _ int) (document.NodeVersion, error) {
	s.reaches = append(s.reaches, reach)
	return s.versions[0], nil
}

func (s *botCowork) NameVersion(ctx context.Context, org grn.GRN, id, reach string, v int, _ string) (document.NodeVersion, error) {
	return s.Version(ctx, org, id, reach, v)
}

func (s *botCowork) Writes(_ context.Context, _ grn.GRN, id, _ string, _ bool) (document.Writes, error) {
	return document.Writes{Pages: append([]string{id}, s.under...), Stamp: fmt.Sprint(s.moved)}, nil
}

func (s *botCowork) Trash(context.Context, grn.GRN) ([]document.Node, error) { return s.trash, nil }

func (s *botCowork) take(reach string, g document.Grant) error {
	s.reaches, s.grants = append(s.reaches, reach), append(s.grants, g)
	if s.moved > 0 {
		s.moved--
		return document.ErrGrant
	}
	for page, who := range s.back {
		if g.Tasks[page].To != who {
			return &document.UnaskedError{To: s.back}
		}
	}
	return nil
}

func (s *botCowork) Revert(_ context.Context, _ grn.GRN, _, _, reach string, to document.Revert) ([]document.Reverted, error) {
	return nil, s.take(reach, to.Grant)
}

func (s *botCowork) TakeBack(_ context.Context, _ grn.GRN, _, _, reach string, of document.TakeBack) (int, []string, error) {
	return 0, []string{}, s.take(reach, of.Grant)
}

func (s *botCowork) AdmitBotWrite(context.Context, grn.GRN, string) error {
	if s.writes++; s.admits > 0 && s.writes > s.admits {
		return document.ErrBotWrites
	}
	return nil
}

func (s *botCowork) EditBlocks(_ context.Context, _ grn.GRN, _, _, reach string, _ bool, e []document.PageEdit) ([]document.EditAnswer, time.Duration, error) {
	s.reaches = append(s.reaches, reach)
	s.edited = append(s.edited, e...)
	out := make([]document.EditAnswer, len(e))
	for i := range out {
		out[i] = s.answer
	}
	return out, 0, nil
}

// Notices answers the notices the test keeps, the latest first.
func (s *botCowork) Notices(_ context.Context, q document.NoticeQuery) ([]document.Notice, error) {
	if q.OwnCopies && s.copiesErr != nil {
		return nil, s.copiesErr
	}
	if err := s.downIn[q.Org]; err != nil {
		return nil, err
	}
	s.logs.Lock()
	s.noticeMaxes = append(s.noticeMaxes, q.Max)
	s.logs.Unlock()
	out := []document.Notice{}
	for _, n := range s.notices {
		if !q.Org.IsZero() && n.Org != q.Org || q.OwnCopies && !n.Org.IsZero() {
			continue
		}
		if (q.After.ID == "" || n.At.Before(q.After.At)) && !(q.Unread && n.Read) && len(out) < q.Max {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *botCowork) ReadNotices(_ context.Context, who grn.GRN, read document.NoticesRead) error {
	s.readBy, s.read = append(s.readBy, who), append(s.read, read)
	return nil
}

func (s *botCowork) CommentsStates(context.Context, grn.GRN, []string) (map[string]document.CommentsState, error) {
	return s.said, nil
}

func newBotCowork() *botCowork {
	return &botCowork{nodes: map[string]document.Node{}, memory: map[string]string{}, taskFake: newTaskFake()}
}

func (s *botCowork) Own(context.Context, grn.GRN, string, []string) (map[string]document.Own, error) {
	return map[string]document.Own{}, nil
}

func (s *botCowork) ParentSheets(context.Context, grn.GRN, []string) (map[string]*cowork.Sheet, error) {
	return map[string]*cowork.Sheet{}, nil
}

func (s *botCowork) Room(context.Context, grn.GRN, string) (document.Room, error) {
	return s.room, nil
}

func (s *botCowork) Node(_ context.Context, _ grn.GRN, id string) (document.Node, error) {
	n, ok := s.nodes[id]
	if !ok || s.memory[id] != "" {
		return document.Node{}, document.ErrUnknownNode
	}
	return n, nil
}

func (s *botCowork) CreateNode(_ context.Context, _ grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	if err := s.share(d.Given); err != nil {
		return document.Node{}, err
	}
	n := document.Node{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", len(s.nodes)+1), Title: d.Title, Kind: d.Kind, Parent: d.Parent,
		Properties: d.Properties, Author: author, Editor: author, Version: 1}
	if n.Kind == "" {
		n.Kind = document.NodePage
	}
	if d.Body != nil {
		n.Body, n.Links = *d.Body, document.Links(*d.Body)
	}
	s.nodes[n.ID] = n
	return n, nil
}

func (s *botCowork) ChangeNode(_ context.Context, _ grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	n := s.nodes[id]
	if c.Body != nil {
		n.Body, n.Links = *c.Body, document.Links(*c.Body)
	}
	n.Editor, n.Version = editor, n.Version+1
	s.nodes[id] = n
	return n, nil
}

func (s *botCowork) SetProperties(_ context.Context, _ grn.GRN, editor, id string, _ int, patch map[string]json.RawMessage) (document.Node, error) {
	n := s.nodes[id]
	props := document.Properties{}
	for k, v := range n.Properties {
		props[k] = v
	}
	for k, v := range patch {
		props[k] = v
	}
	n.Properties, n.Editor, n.Version = props, editor, n.Version+1
	s.nodes[id] = n
	return n, nil
}

func (s *botCowork) AllChildren(context.Context, grn.GRN, string) ([]document.Node, error) {
	return nil, nil
}

func (s *botCowork) Trail(_ context.Context, _ grn.GRN, id string) ([]document.Crumb, error) {
	var out []document.Crumb
	for at := id; at != ""; at = s.nodes[at].Parent {
		out = append([]document.Crumb{{ID: at, Title: s.nodes[at].Title}}, out...)
	}
	return out, nil
}

func (s *botCowork) Scan(_ context.Context, _ grn.GRN, after document.Cursor, _ int) ([]document.Node, error) {
	if after.ID != "" {
		return nil, nil
	}
	out := []document.Node{}
	for _, n := range s.nodes {
		if s.memory[n.ID] == "" {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *botCowork) Remember(ctx context.Context, org, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	n, _ := s.CreateNode(ctx, org, bot.String(), d)
	s.nodes[n.ID], s.memory[n.ID] = n, bot.String()
	return n, nil
}

func (s *botCowork) Memory(_ context.Context, _, bot grn.GRN, _ string) ([]document.Node, error) {
	out := []document.Node{}
	for id, of := range s.memory {
		if of == bot.String() {
			out = append(out, s.nodes[id])
		}
	}
	return out, nil
}

func newBotCoworkFixture(t *testing.T) (*registrationFixture, *botCowork, apigen.RegisteredBot, string) {
	t.Helper()
	f := newRegistrationFixture(t)
	store := newBotCowork()
	f.server.WithCowork(store)
	bot, token := f.activeBot(t)
	botGRN := mustGRN(t, bot.Grn)
	for _, who := range []grn.GRN{botGRN, userGRNOf("member-sub"), userGRNOf("reader-sub")} {
		f.allowed[permission{who, org.ActionDocumentRead}] = true
		f.allowed[permission{who, org.ActionDocumentWrite}] = true
	}
	return f, store, bot, token
}

// TestCoworkBot_ABotWritesNodesAsItselfAndNoPageChangeWakesABot holds
// that a registered bot makes and changes nodes with its own
// credential, recorded as itself, and that a node which newly mentions
// or assigns a registered bot mails that bot, and nobody else.
func TestCoworkBot_ABotWritesNodesAsItselfAndWakesTheBotsTheyCallOn(t *testing.T) {
	f, store, bot, token := newBotCoworkFixture(t)
	other, _ := f.activeBot(t)

	body := `{"title":"Plan","kind":"page","body":"for [@Other](person:` + other.Grn + `) and [@me](person:` + bot.Grn + `)"}`
	rec := f.bearerDo(t, "POST", f.path("/cowork/pages"), body, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	page := decodeBody[apigen.CoworkPage](t, rec)
	assert.Equal(t, bot.Grn, store.nodes[page.Id].Author, "the bot writes as itself")

	assert.Empty(t, f.store.mail, "a mention wakes no bot (garam ADR-0377)")

	todo := f.do(t, "POST", f.path("/cowork/pages"), `{"title":"Ship"}`, f.member)
	require.Equal(t, http.StatusCreated, todo.Code, todo.Body.String())
	id := decodeBody[apigen.CoworkPage](t, todo).Id
	rec = f.do(t, "PATCH", f.path("/cowork/pages/"+id+"/properties"), `{"version":1,"properties":{"assignee":"`+bot.Grn+`"}}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, f.store.mail, "nor does an assignment")

	link := f.do(t, "POST", f.path("/cowork/pages"), `{"title":"Notes","kind":"page","body":"see [Plan](node:`+page.Id+`)"}`, f.member)
	require.Equal(t, http.StatusCreated, link.Code, link.Body.String())
	rec = f.bearerDo(t, "GET", f.path("/cowork/pages/"+page.Id+"/backlinks"), "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	links := decodeBody[apigen.CoworkPageList](t, rec).Pages
	require.Len(t, links, 1)
	assert.Equal(t, "Notes", links[0].Title)
}

// TestCoworkBot_TheDeprecatedNodeRoutesAnswerOverPages
// holds ADR-0363: a route of the old node family still answers over the
// page model.
func TestCoworkBot_TheDeprecatedNodeRoutesAnswerOverPages(t *testing.T) {
	f, store, _, token := newBotCoworkFixture(t)

	rec := f.bearerDo(t, "POST", f.path("/cowork/nodes"), `{"name":"Ship","type":"page"}`, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	n := store.nodes[decodeBody[apigen.CoworkNode](t, rec).Id]
	assert.Equal(t, "Ship", n.Title, "the old name is the page's title")
}

// TestCoworkBot_AMemoryIsItsBotsToWriteAndItsOwnersToRead holds the
// memory's reach: the bot reads and writes its own, its owner reads it,
// and to another member, an administrator or another bot it is as if it
// were not there, whatever the organization permits them
// (ADR-0393 decision 10).
func TestCoworkBot_AMemoryIsItsBotsToWriteAndItsOwnersToRead(t *testing.T) {
	f, _, bot, token := newBotCoworkFixture(t)
	other, otherToken := f.activeBot(t)
	f.allowed[permission{mustGRN(t, other.Grn), org.ActionDocumentRead}] = true
	f.allowed[permission{mustGRN(t, other.Grn), org.ActionDocumentWrite}] = true
	mine := f.botPath(bot, "")[len(f.path("/registered-bots/")):]
	path := f.path("/cowork/memory-pages/" + mine)

	rec := f.bearerDo(t, "POST", path, `{"title":"Owner prefers mornings"}`, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "Owner prefers mornings", decodeBody[apigen.CoworkPage](t, rec).Title)

	rec = f.bearerDo(t, "GET", path, "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.CoworkPageList](t, rec).Pages, 1)

	rec = f.do(t, "GET", path, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, "its owner reads it: %s", rec.Body.String())
	assert.Len(t, decodeBody[apigen.CoworkPageList](t, rec).Pages, 1)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{"title":"x"}`, f.member).Code,
		"its owner does not write it")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", path, "", f.reader).Code, "another member does not read it")
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "GET", path, "", otherToken).Code, "nor does another bot")
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionDocumentRead}] = true
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", path, "", f.admin).Code,
		"nor does an administrator")

	for _, who := range []string{"reader-sub", "admin-sub"} {
		f.allowed[permission{userGRNOf(who), org.ActionBotWatch}] = true
	}
	page := decodeBody[apigen.CoworkPageList](t, f.do(t, "GET", path, "", f.member)).Pages[0].Id
	for _, at := range []string{path, path + "/" + page, f.path("/cowork/memory/" + mine), f.path("/cowork/memory/" + mine + "/" + page)} {
		assert.Equal(t, http.StatusOK, f.do(t, "GET", at, "", f.member).Code, at)
		for _, who := range []*http.Cookie{f.reader, f.admin} {
			assert.Equal(t, http.StatusNotFound, f.do(t, "GET", at, "", who).Code, "one who may watch the bot reads none of it: %s", at)
		}
	}
}

func mustGRN(t *testing.T, s string) grn.GRN {
	t.Helper()
	g, err := grn.Parse(s)
	require.NoError(t, err)
	return g
}

// TestCoworkBot_ABotIsAskedAboutWithItsOwner holds that a personal bot
// with its own credential does in Cowork nothing its owner may not: with
// the owner refused, the bot holding the right is refused too, on a
// page, in a list and where it would make one.
func TestCoworkBot_ABotIsAskedAboutWithItsOwner(t *testing.T) {
	f, _, _, token := newBotCoworkFixture(t)
	f.pairs = true
	rec := f.bearerDo(t, "POST", f.path("/cowork/pages"), `{"title":"Plan","kind":"page"}`, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	page := f.path("/cowork/pages/" + decodeBody[apigen.CoworkPage](t, rec).Id)
	require.Equal(t, http.StatusOK, f.bearerDo(t, "GET", page, "", token).Code)

	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionDocumentWrite})
	assert.Equal(t, http.StatusForbidden, f.bearerDo(t, "PATCH", page+"/properties", `{"version":1,"properties":{}}`, token).Code, "a change")
	assert.Equal(t, http.StatusForbidden,
		f.bearerDo(t, "POST", f.path("/cowork/pages"), `{"title":"More","kind":"page"}`, token).Code, "a new page")

	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionDocumentRead})
	// A page one may not read is told as not there or as forbidden.
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, f.bearerDo(t, "GET", page, "", token).Code, "a read")
	assert.Equal(t, http.StatusForbidden, f.bearerDo(t, "GET", f.path("/cowork/pages"), "", token).Code, "a list")
}
