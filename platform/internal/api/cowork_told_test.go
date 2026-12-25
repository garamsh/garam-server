package api_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	garamapi "github.com/garamsh/garam/api"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// kept is what the pages of tellingCowork say, which a caller who may not
// read is never told.
const kept = "Hidden budget"

// tellingCowork is botCowork whose every page and version says kept.
type tellingCowork struct{ *botCowork }

func (s tellingCowork) told(n document.Node) document.Node {
	n.Title, n.Body = kept, kept+n.Body
	n.Properties = document.Properties{"note": json.RawMessage(`"` + kept + `"`)}
	n.Sheet = &cowork.Sheet{Template: kept}
	n.Author, n.Editor, n.Parent = kept, kept, kept
	n.Runs = []document.Run{{Note: kept}}
	return n
}

func (s tellingCowork) CreateNode(ctx context.Context, org grn.GRN, author string, d document.NodeDraft) (document.Node, error) {
	n, err := s.botCowork.CreateNode(ctx, org, author, d)
	return s.told(n), err
}

func (s tellingCowork) ChangeNode(ctx context.Context, org grn.GRN, editor, id string, c document.NodeChange) (document.Node, error) {
	n, err := s.botCowork.ChangeNode(ctx, org, editor, id, c)
	return s.told(n), err
}

func (s tellingCowork) AssignPage(ctx context.Context, org grn.GRN, editor, id string, version int, patch map[string]json.RawMessage, g document.Given) (document.Node, error) {
	n, err := s.botCowork.AssignPage(ctx, org, editor, id, version, patch, g)
	return s.told(n), err
}

func (s tellingCowork) ChangeLegacy(ctx context.Context, org grn.GRN, editor, id string, c document.LegacyChange) (document.Node, error) {
	n, err := s.botCowork.ChangeLegacy(ctx, org, editor, id, c)
	return s.told(n), err
}

func (s tellingCowork) Unfitted(context.Context, grn.GRN, string, func(*cowork.Sheet) cowork.Sheet) (map[string]string, error) {
	return nil, nil
}

func (s tellingCowork) ChangeSheet(_ context.Context, _ grn.GRN, _, id string, _ cowork.Sheet, _ int, _ map[string]string) (document.Node, error) {
	return s.told(s.nodes[id]), nil
}

func (s tellingCowork) RecordRun(_ context.Context, _ grn.GRN, _, id string, _ document.Run) (document.Node, error) {
	return s.told(s.nodes[id]), nil
}

func (s tellingCowork) Remember(ctx context.Context, org, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	n, err := s.botCowork.Remember(ctx, org, bot, d)
	return s.told(n), err
}

func (s tellingCowork) ChangeMemory(_ context.Context, _, _ grn.GRN, id string, _ document.NodeChange) (document.Node, error) {
	return s.told(document.Node{ID: id, Version: 2}), nil
}

func (s tellingCowork) Forget(context.Context, grn.GRN, grn.GRN, string) error { return nil }

func (s tellingCowork) ForgetMoved(context.Context, grn.GRN, grn.GRN, []document.MovedPage) ([]string, error) {
	return nil, nil
}

func (s tellingCowork) SharedPage(_ context.Context, _, share string) (document.SharedPage, error) {
	return document.SharedPage{Share: share, Kind: document.SharedCopy, Owner: kept, OwnerName: kept, Name: kept, Body: kept, Version: 3, Role: document.RoleEdit,
		Comments: []document.Comment{{Body: kept}}}, nil
}

func (s tellingCowork) ChangeShared(ctx context.Context, recipient, share, _ string, _ int) (document.SharedPage, error) {
	return s.SharedPage(ctx, recipient, share)
}

func (s tellingCowork) ShareOn(_ context.Context, recipient, share string) (document.CommentsOn, error) {
	return document.CommentsOn{Recipient: recipient, Share: share}, nil
}

func (s tellingCowork) Comment(_ context.Context, _ document.CommentsOn, who string, d document.CommentDraft, _ document.CommentTelling) (document.Comment, error) {
	return document.Comment{ID: "c1", Thread: "c1", Author: who, Body: d.Body}, nil
}

func (s tellingCowork) NameVersion(_ context.Context, _ grn.GRN, _, _ string, version int, name string) (document.NodeVersion, error) {
	return document.NodeVersion{Version: version, Kind: "edit", Title: kept, Name: name, Editor: kept, Authors: []string{kept},
		Properties: document.Properties{"note": json.RawMessage(`"` + kept + `"`)}, Sheet: &cowork.Sheet{Template: kept}}, nil
}

// The upload the store answers is of the four bytes the test sends, and
// its page has another file since.
func (s tellingCowork) StartUpload(context.Context, grn.GRN, string, document.UploadDraft) (document.Upload, error) {
	return document.Upload{ID: anyUpload, Size: 4, New: true}, nil
}

func (s tellingCowork) Upload(ctx context.Context, org grn.GRN, by, _ string) (document.Upload, error) {
	return s.StartUpload(ctx, org, by, document.UploadDraft{})
}

func (s tellingCowork) PutUploadPart(context.Context, grn.GRN, string, string, int, []byte) error {
	return nil
}

func (s tellingCowork) FinishUpload(context.Context, grn.GRN, string, string) (document.Node, error) {
	n := s.told(document.Node{ID: liveID, Version: 2})
	n.File = &document.FileInfo{ID: liveID, Name: kept, MediaType: kept}
	return n, nil
}

func (s tellingCowork) CancelUpload(context.Context, grn.GRN, string, string) error { return nil }

func (s tellingCowork) HoldPiece(document.Way, grn.GRN, string, string) (func(), error) {
	return func() {}, nil
}

// tellingLive is a page whose live state says kept.
type tellingLive struct{ *liveStub }

func (s tellingLive) PushLive(_ context.Context, _ grn.GRN, _, id string, _ []byte) (document.LivePush, error) {
	return document.LivePush{Node: tellingCowork{}.told(document.Node{ID: id, Version: 2}), Revision: 5}, nil
}

// coworkWrite is one operation that writes Cowork by a bot's delegated
// token: a body it takes, and one that gives a page's task to %s, "" for
// an operation that sets no assignee.
type coworkWrite struct {
	body, gives string
	// back says that the assignee is the one the page had, which the
	// store answers and the body does not name.
	back bool
	// asks is the action the token is for, where it is not
	// iam:document.write.
	asks string
}

// coworkWrites are every such operation. One garam adds is written here,
// with how it gives a task where it does, before
// TestCoworkWrites_EveryOneADelegatedTokenMakes passes again.
var coworkWrites = map[string]coworkWrite{
	"createCoworkPage":        {body: `{"title":"Sent"}`, gives: `{"title":"Sent","properties":{"assignee":"%s"}}`},
	"createCoworkNode":        {body: `{"name":"Sent","type":"page"}`, gives: `{"name":"Sent","type":"todo","todo":{"assignee":"%s"}}`},
	"createCoworkTask":        {body: `{"title":"Sent"}`, gives: `{"title":"Sent","assignee":"%s"}`},
	"changeCoworkPage":        {body: `{"version":1,"body":"Sent"}`},
	"changeCoworkNode":        {body: `{"version":1,"body":"Sent"}`, gives: `{"version":1,"todo":{"assignee":"%s"}}`},
	"setCoworkPageProperties": {body: `{"version":1,"properties":{"status":"doing"}}`, gives: `{"version":1,"properties":{"assignee":"%s"}}`},
	"changeCoworkPageSheet":   {body: `{"version":1,"sheet":{"properties":[],"views":[]}}`},
	"moveCoworkTask":          {body: `{"move":"take","over":"m1"}`, gives: `{"move":"assign","over":"m1","to":"%s"}`},
	"withdrawCoworkQuestion":  {body: `{}`},
	"editCoworkPage":          {body: editBody},
	"revertCoworkPage":        {body: `{"version":1}`, gives: `{"version":1}`, back: true},
	"takeBackCoworkPageChanges": {
		body: `{"principal":"grn:root/iam/user/reader-sub","since":1}`, gives: `{"principal":"grn:root/iam/user/reader-sub","since":1}`, back: true,
	},
	"nameCoworkPageVersion":      {body: `{"name":"Sent"}`},
	"pushCoworkPageLive":         {body: `{"update":"AQI="}`},
	"pushCoworkLive":             {body: `{"update":"AQI="}`},
	"recordCoworkPageRun":        {body: `{"outcome":"done"}`},
	"recordCoworkTodoRun":        {body: `{"outcome":"done"}`},
	"changeBotCoworkSharedPage":  {body: `{"version":3,"body":"Sent"}`},
	"commentCoworkNode":          {body: `{"body":"Sent"}`, asks: org.ActionDocumentComment},
	"commentBotCoworkSharedPage": {body: `{"body":"Sent"}`, asks: org.ActionDocumentComment},
	// The bots' memory keeps no tasks.
	"rememberCoworkPage":     {body: `{"title":"Sent"}`},
	"rememberCowork":         {body: `{"name":"Sent","type":"page"}`},
	"changeCoworkMemoryPage": {body: `{"version":1,"body":"Sent"}`},
	"changeCoworkMemory":     {body: `{"version":1,"body":"Sent"}`},
	"forgetCoworkMemory":     {body: ``},
	"forgetMovedMemory":      {body: `{"pages":[{"id":"` + liveID + `","version":1}]}`},
	// A file gives no page to anybody.
	"startCoworkUpload":   {body: `{"name":"Sent","size":4}`},
	"putCoworkUploadPart": {body: `Sent`},
	"finishCoworkUpload":  {body: ``},
	"cancelCoworkUpload":  {body: ``},
}

// TestCoworkWrites_EveryOneADelegatedTokenMakes calls every operation of
// openapi.yaml that writes Cowork by a bot's delegated token for
// iam:document.write alone, or for the one action it asks instead. Such a
// token may not read: the answer holds
// what was sent, the ID and the version, and nothing the page says
// (ADR-0381 decision 12). Nor may it give anybody but the bot a task,
// which takes iam:message.send, and every operation that sets an
// assignee asks for it.
func TestCoworkWrites_EveryOneADelegatedTokenMakes(t *testing.T) {
	yes := func(policydecision.Question) bool { return true }
	reader := userGRNOf("reader-sub").String()
	setup := func(t *testing.T) (delegatedRead, *botCowork) {
		d := newDelegatedRead(t, deskSession{})
		d.f.probe, d.f.grants = yes, yes
		store := newBotCowork()
		me := json.RawMessage(`"` + d.bot.String() + `"`)
		store.nodes[liveID] = document.Node{ID: liveID, Title: kept, Body: kept, Kind: document.NodePage, Version: 1, Author: d.bot.String(),
			Properties: document.Properties{"assignee": me, "requested_by": me}}
		store.moves[liveID] = []document.Moved{{ID: "m1", Kind: document.MovedAssign, By: d.bot.String(), To: d.bot.String(), Status: cowork.StatusPlanned}}
		store.questions[liveID] = []document.Asked{{ID: anyQuestion, By: d.bot.String(), Page: liveID, Question: cowork.Question{Text: kept}}}
		d.f.server.WithCowork(tellingCowork{store}).WithLive(tellingLive{&liveStub{}}, feedStub{events: make(chan document.LiveEvent)})
		return d, store
	}
	d, _ := setup(t)
	known := map[string]string{"org": d.f.slug, "bot": d.slug, "page": liveID, "node": liveID, "question": anyQuestion, "upload": anyUpload, "part": "0", "Garam-Contract-Version": operator.ContractVersion}
	unbuilt := unbuiltOperations(t)
	met := 0
	for _, op := range spectest.Operations(t, garamapi.OpenAPI, known) {
		if op.Method == http.MethodGet || !strings.Contains(op.Path, "/cowork/") || slices.Contains(unbuilt, op.ID) {
			continue
		}
		way, written := coworkWrites[op.ID]
		// Each is met on a store of its own, by an organization and a bot
		// of the same path.
		d, store := setup(t)
		path := strings.NewReplacer(known["org"], d.f.slug, known["bot"], d.slug).Replace(op.Path)
		send := func(body string, scope ...string) *httptest.ResponseRecorder {
			return d.sendWith(t, op.Method, path, body, d.issueFor(t, d.bot, scope...), d.proving, op.Header)
		}
		rec := send(way.body, cmp.Or(way.asks, org.ActionDocumentWrite))
		if !written {
			assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code,
				"%s writes Cowork by a delegated token and is not among coworkWrites: %s", op.ID, rec.Body.String())
			continue
		}
		met++
		assert.Less(t, rec.Code, 300, "%s: %s", op.ID, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), kept, "%s tells what the token may not read", op.ID)
		if way.gives == "" {
			continue
		}
		d, store = setup(t)
		path = strings.NewReplacer(known["org"], d.f.slug, known["bot"], d.slug).Replace(op.Path)
		body := way.gives
		if way.back {
			store.back = map[string]string{liveID: reader}
		} else {
			body = fmt.Sprintf(way.gives, reader)
		}
		refused := send(body, org.ActionDocumentWrite)
		assert.Equal(t, http.StatusForbidden, refused.Code, "%s gives a task without asking for %s: %s", op.ID, message.ActionSend, refused.Body.String())
		assert.True(t, refusedForScope(refused.Body.Bytes()), "%s: %s", op.ID, refused.Body.String())
		allowed := send(body, org.ActionDocumentWrite, message.ActionSend)
		assert.Less(t, allowed.Code, 300, "control: %s: %s", op.ID, allowed.Body.String())
	}
	assert.Equal(t, len(coworkWrites), met, "every one of coworkWrites is an operation garam describes")

	d, _ = setup(t)
	rec := d.send(t, "PATCH", d.f.path("/cowork/pages/"+liveID), `{"version":1,"body":"Sent"}`, d.issueFor(t, d.bot, org.ActionDocumentWrite, org.ActionDocumentRead), d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), kept, "control: a token that may read is told")
}

const (
	anyQuestion = "0e5f6a10-0000-4000-8000-00000000000f"
	anyUpload   = "0e5f6a10-0000-4000-8000-00000000000e"
)

// TestCoworkWrites_AWriterIsToldWhatItSentAndWhatToWriteOver holds what
// is left in such an answer.
func TestCoworkWrites_AWriterIsToldWhatItSentAndWhatToWriteOver(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	store := newBotCowork()
	d.f.server.WithCowork(tellingCowork{store})
	yes := func(policydecision.Question) bool { return true }
	d.f.probe, d.f.grants = yes, yes
	store.nodes[liveID] = document.Node{ID: liveID, Title: kept, Kind: document.NodePage, Version: 4}
	send := func(method, path, body string) *httptest.ResponseRecorder {
		return d.send(t, method, d.f.path(path), body, d.issueFor(t, d.bot, org.ActionDocumentWrite), d.proving)
	}
	rec := send("PATCH", "/cowork/pages/"+liveID, `{"version":4,"body":"Sent"}`)
	page := decodeBody[apigen.CoworkPage](t, rec)
	assert.Equal(t, []any{liveID, 5, "Sent", ""}, []any{page.Id, page.Version, *page.Body, page.Title})

	rec = send("POST", "/cowork/tasks", `{"title":"Ship"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	task := decodeBody[apigen.CoworkTask](t, rec)
	assert.Equal(t, []any{"Ship", d.bot.String(), "m1"}, []any{task.Title, task.Assignee.Id, task.Last.Id})
	rec = send("POST", "/cowork/pages/"+task.Page+"/task/moves", `{"move":"take","over":"`+task.Last.Id+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.CoworkStatus("doing"), decodeBody[apigen.CoworkTask](t, rec).Status)
	assert.NotContains(t, rec.Body.String(), "Ship")
}
