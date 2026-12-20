package api_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// botCowork is a Cowork store that keeps the nodes the routes for bots
// read and write; what a test does not reach is the embedded nil store.
type botCowork struct {
	document.NodeStore
	nodes  map[string]document.Node
	memory map[string]string // a memory node's id to the bot it is of
}

func newBotCowork() *botCowork {
	return &botCowork{nodes: map[string]document.Node{}, memory: map[string]string{}}
}

func (s *botCowork) Node(_ context.Context, _ grn.GRN, id string) (document.Node, error) {
	n, ok := s.nodes[id]
	if !ok || s.memory[id] != "" {
		return document.Node{}, errorx.New(errorx.KindNotFound, "no such node")
	}
	return n, nil
}

func (s *botCowork) CreateNode(_ context.Context, _ grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	n := document.Node{ID: "n" + strconv.Itoa(len(s.nodes)+1), Name: d.Name, Path: d.Name, Type: d.Type,
		Properties: d.Properties, Todo: d.Todo, Author: author, Editor: author, Version: 1}
	if d.Body != nil {
		n.Body = *d.Body
	}
	s.nodes[n.ID] = n
	return n, nil
}

func (s *botCowork) ChangeNode(_ context.Context, _ grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	n := s.nodes[id]
	if c.Body != nil {
		n.Body = *c.Body
	}
	if c.Properties != nil {
		n.Properties = c.Properties
	}
	n.Editor, n.Version = editor, n.Version+1
	s.nodes[id] = n
	return n, nil
}

func (s *botCowork) Backlinks(_ context.Context, _ grn.GRN, id string) ([]document.Node, error) {
	out := []document.Node{}
	for _, n := range s.nodes {
		if n.ID != id && s.memory[n.ID] == "" && strings.Contains(n.Body, document.LinkTarget(id)) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *botCowork) Remember(ctx context.Context, org, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	n, _ := s.CreateNode(ctx, org, bot.String(), d)
	n.Path = document.MemoryOf(bot.Identifier) + "/" + n.Name
	s.nodes[n.ID], s.memory[n.ID] = n, bot.String()
	return n, nil
}

func (s *botCowork) Memory(_ context.Context, _, bot grn.GRN, _, _ string) ([]document.Node, error) {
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

// TestCoworkBot_ABotWritesNodesAsItselfAndWakesTheBotsTheyCallOn holds
// that a registered bot makes and changes nodes with its own
// credential, recorded as itself, and that a node which newly mentions
// or assigns a registered bot mails that bot, and nobody else.
func TestCoworkBot_ABotWritesNodesAsItselfAndWakesTheBotsTheyCallOn(t *testing.T) {
	f, store, bot, token := newBotCoworkFixture(t)
	other, _ := f.activeBot(t)

	body := `{"name":"Plan","type":"page","body":"for [@Other](person:` + other.Grn + `) and [@me](person:` + bot.Grn + `)"}`
	rec := f.bearerDo(t, "POST", f.path("/cowork/nodes"), body, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	page := decodeBody[apigen.CoworkNode](t, rec)
	assert.Equal(t, bot.Grn, store.nodes[page.Id].Author, "the bot writes as itself")

	require.Len(t, f.store.mail, 1, "the mentioned bot is woken, the writer not")
	assert.Equal(t, other.Grn, f.store.mail[0].Bot.String())
	assert.Equal(t, bot.Grn, f.store.mail[0].Person.String(), "the mail is from the writer")
	assert.Contains(t, f.store.mail[0].Body, "You are mentioned in \"Plan\"")

	todo := f.do(t, "POST", f.path("/cowork/nodes"), `{"name":"Ship","type":"todo"}`, f.member)
	require.Equal(t, http.StatusCreated, todo.Code, todo.Body.String())
	id := decodeBody[apigen.CoworkNode](t, todo).Id
	rec = f.do(t, "PATCH", f.path("/cowork/nodes/"+id), `{"properties":{"Owner":"`+bot.Grn+`"}}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, f.store.mail, 2)
	assert.Equal(t, bot.Grn, f.store.mail[1].Bot.String(), "the assigned bot is woken")
	assert.Contains(t, f.store.mail[1].Body, "names you")

	rec = f.do(t, "PATCH", f.path("/cowork/nodes/"+id), `{"body":"still yours"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, f.store.mail, 2, "a bot already named is not woken again")

	link := f.do(t, "POST", f.path("/cowork/nodes"), `{"name":"Notes","type":"page","body":"see [Plan](node:`+page.Id+`)"}`, f.member)
	require.Equal(t, http.StatusCreated, link.Code, link.Body.String())
	rec = f.bearerDo(t, "GET", f.path("/cowork/nodes/"+page.Id+"/backlinks"), "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	links := decodeBody[apigen.CoworkNodeList](t, rec).Nodes
	require.Len(t, links, 1)
	assert.Equal(t, "Notes", links[0].Name)
}

// TestCoworkBot_ABotLeavesTheToDoAsItWroteIt holds that a to-do a
// registered bot makes is handed to the store as the bot wrote it: the
// API no longer puts the bot's owner in its place, and the store
// answers the defaults (ADR-0336). An accountable the bot names stays.
func TestCoworkBot_ABotLeavesTheToDoAsItWroteIt(t *testing.T) {
	f, store, _, token := newBotCoworkFixture(t)

	rec := f.bearerDo(t, "POST", f.path("/cowork/nodes"), `{"name":"Ship","type":"todo","todo":{}}`, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	n := store.nodes[decodeBody[apigen.CoworkNode](t, rec).Id]
	require.NotNil(t, n.Todo)
	assert.Empty(t, n.Todo.Accountable, "the API fills no one in the bot's place")

	named := `{"name":"Read","type":"todo","todo":{"accountable":"` + userGRNOf("reader-sub").String() + `","status":"planned"}}`
	rec = f.bearerDo(t, "POST", f.path("/cowork/nodes"), named, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	n = store.nodes[decodeBody[apigen.CoworkNode](t, rec).Id]
	assert.Equal(t, userGRNOf("reader-sub").String(), n.Todo.Accountable, "an accountable the bot names stays")
}

// TestCoworkBot_AMemoryIsItsBotsToWriteAndItsOwnersToRead holds the
// memory drawer's reach: the bot reads and writes its own, its owner
// reads it through the owner role's iam:bot.watch, and another member,
// an administrator or another bot answers as if it were not there,
// until the policy lets them watch it.
func TestCoworkBot_AMemoryIsItsBotsToWriteAndItsOwnersToRead(t *testing.T) {
	f, _, bot, token := newBotCoworkFixture(t)
	other, otherToken := f.activeBot(t)
	f.allowed[permission{mustGRN(t, other.Grn), org.ActionDocumentRead}] = true
	f.allowed[permission{mustGRN(t, other.Grn), org.ActionDocumentWrite}] = true
	mine := f.botPath(bot, "")[len(f.path("/registered-bots/")):]
	path := f.path("/cowork/memory/" + mine)

	rec := f.bearerDo(t, "POST", path, `{"name":"Owner prefers mornings","type":"page"}`, token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, ".memory/"+mine+"/Owner prefers mornings", decodeBody[apigen.CoworkNode](t, rec).Path)

	rec = f.bearerDo(t, "GET", path, "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.CoworkNodeList](t, rec).Nodes, 1)

	rec = f.do(t, "GET", path, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, "its owner reads it: %s", rec.Body.String())
	assert.Len(t, decodeBody[apigen.CoworkNodeList](t, rec).Nodes, 1)

	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", path, `{"name":"x","type":"page"}`, f.member).Code,
		"its owner does not write it")
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", path, "", f.reader).Code, "another member does not read it")
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "GET", path, "", otherToken).Code, "nor does another bot")
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionDocumentRead}] = true
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", path, "", f.admin).Code,
		"nor does an administrator, who holds no iam:bot.watch on it (ADR-0351)")

	f.allowed[permission{userGRNOf("reader-sub"), org.ActionBotWatch}] = true
	assert.Equal(t, http.StatusOK, f.do(t, "GET", path, "", f.reader).Code,
		"a member the policy lets watch the bot reads it: the policy decides, not ownership")
}

func mustGRN(t *testing.T, s string) grn.GRN {
	t.Helper()
	g, err := grn.Parse(s)
	require.NoError(t, err)
	return g
}
