package api_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/document"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/policydecision"
)

// memoryDocuments holds what the Postgres store holds, in the same
// terms: a document and a folder belong to one organization, and a
// change is applied by document.Apply, which the Postgres store calls
// too. The store's own contract against Postgres is held by the
// integration suite.
type memoryDocuments struct {
	docs     []document.Document
	orgs     map[string]grn.GRN
	versions map[string]map[int]string
	folders  map[grn.GRN]map[string]document.Folder
}

func (m *memoryDocuments) Folders(_ context.Context, o grn.GRN) ([]document.Folder, int, error) {
	var out []document.Folder
	for id, f := range m.folders[o] {
		for _, d := range m.docs {
			if m.orgs[d.ID] == o && d.Folder == id {
				f.Documents++
			}
		}
		out = append(out, f)
	}
	top := 0
	for _, d := range m.docs {
		if m.orgs[d.ID] == o && d.Folder == "" {
			top++
		}
	}
	return out, top, nil
}

func (m *memoryDocuments) CreateFolder(_ context.Context, o grn.GRN, _, name string) (document.Folder, error) {
	for _, f := range m.folders[o] {
		if f.Name == name {
			return document.Folder{}, document.ErrFolderTaken
		}
	}
	if m.folders[o] == nil {
		m.folders[o] = map[string]document.Folder{}
	}
	f := document.Folder{ID: "f-" + strconv.Itoa(len(m.folders[o])+1), Name: name}
	m.folders[o][f.ID] = f
	return f, nil
}

func (m *memoryDocuments) List(_ context.Context, o grn.GRN, folder, before string) (document.Page, error) {
	start := 0
	if before != "" {
		n, err := strconv.Atoi(before)
		if err != nil {
			return document.Page{}, document.ErrCursor
		}
		start = n
	}
	var all []document.Summary
	for i := len(m.docs) - 1; i >= 0; i-- {
		d := m.docs[i]
		if m.orgs[d.ID] != o || folder == "top" && d.Folder != "" || folder != "" && folder != "top" && d.Folder != folder {
			continue
		}
		all = append(all, d.Summary)
	}
	if start > len(all) {
		start = len(all)
	}
	page := document.Page{Documents: all[start:]}
	if len(page.Documents) > 2 {
		page.Documents, page.Next = page.Documents[:2], strconv.Itoa(start+2)
	}
	return page, nil
}

func (m *memoryDocuments) find(o grn.GRN, id string) (int, error) {
	for i, d := range m.docs {
		if d.ID == id && m.orgs[id] == o {
			return i, nil
		}
	}
	return 0, document.ErrUnknown
}

func (m *memoryDocuments) Get(_ context.Context, o grn.GRN, id string) (document.Document, error) {
	i, err := m.find(o, id)
	if err != nil {
		return document.Document{}, err
	}
	return m.docs[i], nil
}

func (m *memoryDocuments) Create(_ context.Context, o grn.GRN, author string, d document.Draft) (document.Document, error) {
	if _, ok := m.folders[o][d.Folder]; d.Folder != "" && !ok {
		return document.Document{}, document.ErrUnknownFolder
	}
	id := "d-" + strconv.Itoa(len(m.docs)+1)
	at := time.Unix(int64(len(m.docs)+1), 0).UTC()
	made := document.Document{Summary: document.Summary{
		ID: id, Title: d.Title, Description: d.Description, Format: d.Format, Folder: d.Folder, Access: d.Access,
		Author: author, Editor: author, Version: 1, CreatedAt: at, ChangedAt: at,
	}, Content: d.Content}
	m.docs = append(m.docs, made)
	m.orgs[id] = o
	m.versions[id] = map[int]string{1: d.Content}
	return made, nil
}

func (m *memoryDocuments) Change(_ context.Context, o grn.GRN, editor, id string, c document.Change, privileged bool) (document.Document, error) {
	i, err := m.find(o, id)
	if err != nil {
		return document.Document{}, err
	}
	if _, ok := m.folders[o][derefString(c.Folder)]; c.Folder != nil && *c.Folder != "" && !ok {
		return document.Document{}, document.ErrUnknownFolder
	}
	next, isNew, err := document.Apply(m.docs[i], editor, c, privileged, func(v int) (string, error) { return m.versions[id][v], nil })
	if err != nil {
		return document.Document{}, err
	}
	if isNew {
		m.versions[id][next.Version] = next.Content
	}
	m.docs[i] = next
	return next, nil
}

func (m *memoryDocuments) MoveOwn(_ context.Context, o grn.GRN, author, folder string) (int, error) {
	if _, ok := m.folders[o][folder]; folder != "" && !ok {
		return 0, document.ErrUnknownFolder
	}
	moved := 0
	for i, d := range m.docs {
		if m.orgs[d.ID] == o && d.Author == author && d.Folder != folder {
			m.docs[i].Folder = folder
			moved++
		}
	}
	return moved, nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type documentFixture struct {
	*registrationFixture
	store *memoryDocuments
}

func newDocumentFixture(t *testing.T) *documentFixture {
	t.Helper()
	f := newRegistrationFixture(t)
	store := &memoryDocuments{orgs: map[string]grn.GRN{}, versions: map[string]map[int]string{}, folders: map[grn.GRN]map[string]document.Folder{}}
	f.server.WithDocuments(store)
	for _, sub := range []string{"admin-sub", "member-sub", "reader-sub"} {
		f.allowed[permission{userGRNOf(sub), org.ActionDocumentRead}] = true
		f.allowed[permission{userGRNOf(sub), org.ActionDocumentWrite}] = true
	}
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionDocumentManage}] = true
	f.answers(func(q policydecision.Question) (bool, error) { return f.allowed[permission{q.Subject, q.Action}], nil })
	return &documentFixture{registrationFixture: f, store: store}
}

func (f *documentFixture) write(t *testing.T, who *http.Cookie, body string) apigen.Document {
	t.Helper()
	rec := f.do(t, "POST", f.path("/documents"), body, who)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeBody[apigen.Document](t, rec)
}

const note = `{"title":"Release notes","format":"md","content":"one\ntwo\nthree\n"}`

func TestDocuments_AMemberWritesAndReadsADocument(t *testing.T) {
	f := newDocumentFixture(t)
	made := f.write(t, f.member, note)
	assert.Equal(t, userGRNOf("member-sub").String(), made.Author, "the author is the caller")
	assert.Equal(t, apigen.Edit, made.Access, "members edit unless said otherwise")
	assert.Equal(t, 1, made.Version)
	assert.True(t, made.CanEdit)
	assert.True(t, made.CanShare)

	rec := f.do(t, "GET", f.path("/documents/"+made.Id), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.Document](t, rec)
	assert.Equal(t, "one\ntwo\nthree\n", got.Content)
	assert.True(t, got.CanEdit, "another member edits a document that allows it")
	assert.False(t, got.CanShare, "and does not share it")
}

func TestDocuments_AListHoldsNoContentAndIsReadAPageAtATime(t *testing.T) {
	f := newDocumentFixture(t)
	for i := range 3 {
		f.write(t, f.member, `{"title":"n`+strconv.Itoa(i)+`","format":"txt","content":"x"}`)
	}
	rec := f.do(t, "GET", f.path("/documents"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	first := decodeBody[apigen.DocumentList](t, rec)
	require.Len(t, first.Documents, 2)
	assert.Equal(t, "n2", first.Documents[0].Title, "the latest change first")
	require.NotNil(t, first.Next)
	assert.NotContains(t, rec.Body.String(), `"content"`)

	rec = f.do(t, "GET", f.path("/documents?before="+*first.Next), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	second := decodeBody[apigen.DocumentList](t, rec)
	assert.Len(t, second.Documents, 1)
	assert.Nil(t, second.Next)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", f.path("/documents?before=x"), "", f.reader).Code)
}

func TestDocuments_FoldersHoldDocumentsAndCountThem(t *testing.T) {
	f := newDocumentFixture(t)
	rec := f.do(t, "POST", f.path("/document-folders"), `{"name":"garam"}`, f.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	folder := decodeBody[apigen.DocumentFolder](t, rec)
	assert.Equal(t, http.StatusConflict, f.do(t, "POST", f.path("/document-folders"), `{"name":"garam"}`, f.member).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/document-folders"), `{"name":" "}`, f.member).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/document-folders"), `{"name":"two\nlines"}`, f.member).Code, "a name is one line, as on the desktop")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/document-folders"), `{"name":"tab\there"}`, f.member).Code)

	f.write(t, f.member, `{"title":"in","format":"txt","content":"x","folder":"`+folder.Id+`"}`)
	f.write(t, f.member, `{"title":"out","format":"txt","content":"x"}`)
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path("/documents"), `{"title":"t","format":"txt","content":"x","folder":"nope"}`, f.member).Code)

	rec = f.do(t, "GET", f.path("/document-folders"), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	list := decodeBody[apigen.DocumentFolderList](t, rec)
	require.Len(t, list.Folders, 1)
	assert.Equal(t, 1, list.Folders[0].Documents)
	assert.Equal(t, 1, list.Top)

	rec = f.do(t, "GET", f.path("/documents?folder="+folder.Id), "", f.reader)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "in", decodeBody[apigen.DocumentList](t, rec).Documents[0].Title)
	rec = f.do(t, "GET", f.path("/documents?folder=top"), "", f.reader)
	assert.Equal(t, "out", decodeBody[apigen.DocumentList](t, rec).Documents[0].Title)
}

func TestDocuments_AMemberMovesTheDocumentsTheyMadeIntoAFolder(t *testing.T) {
	f := newDocumentFixture(t)
	folder := decodeBody[apigen.DocumentFolder](t, f.do(t, "POST", f.path("/document-folders"), `{"name":"garam"}`, f.member))
	mine := f.write(t, f.member, note)
	already := f.write(t, f.member, `{"title":"there","format":"txt","content":"x","folder":"`+folder.Id+`"}`)
	theirs := f.write(t, f.admin, `{"title":"admin's","format":"txt","content":"x"}`)

	rec := f.do(t, "POST", f.path("/documents/mine"), `{"folder":"`+folder.Id+`"}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, 1, decodeBody[apigen.DocumentMoved](t, rec).Moved, "the one that was elsewhere")
	got := decodeBody[apigen.Document](t, f.do(t, "GET", f.path("/documents/"+mine.Id), "", f.member))
	require.NotNil(t, got.Folder)
	assert.Equal(t, folder.Id, *got.Folder)
	assert.Equal(t, 1, got.Version, "filing writes no version")
	assert.Nil(t, decodeBody[apigen.Document](t, f.do(t, "GET", f.path("/documents/"+theirs.Id), "", f.member)).Folder, "another member's stays")
	_ = already

	rec = f.do(t, "POST", f.path("/documents/mine"), `{}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 2, decodeBody[apigen.DocumentMoved](t, rec).Moved, "none named is the top")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path("/documents/mine"), `{"folder":"nope"}`, f.member).Code)
}

func TestDocuments_TwoEditorsWhoChangedDifferentPlacesBothKeepTheirWork(t *testing.T) {
	f := newDocumentFixture(t)
	made := f.write(t, f.member, note)
	rec := f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"ONE\ntwo\nthree\n","version":1}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, 2, decodeBody[apigen.Document](t, rec).Version)

	rec = f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"one\ntwo\nTHREE\n","version":1}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.Document](t, rec)
	assert.Equal(t, "ONE\ntwo\nTHREE\n", got.Content)
	assert.Equal(t, 3, got.Version)
	assert.Equal(t, userGRNOf("admin-sub").String(), got.Editor)
	assert.Equal(t, userGRNOf("member-sub").String(), got.Author)
}

func TestDocuments_AChangeWhereOthersChangedTheSamePlaceIsAConflict(t *testing.T) {
	f := newDocumentFixture(t)
	made := f.write(t, f.member, note)
	require.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"ONE\ntwo\nthree\n","version":1}`, f.member).Code)
	rec := f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"uno\ntwo\nthree\n","version":1}`, f.admin)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"x","version":9}`, f.admin).Code, "a version it never had")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"title":"Release notes"}`, f.admin).Code, "a change that changes nothing")
}

func TestDocuments_SharingDecidesWhoChangesADocument(t *testing.T) {
	f := newDocumentFixture(t)
	made := f.write(t, f.member, strings.Replace(note, `"format"`, `"access":"view","format"`, 1))
	assert.Equal(t, apigen.View, made.Access)

	rec := f.do(t, "GET", f.path("/documents/"+made.Id), "", f.reader)
	got := decodeBody[apigen.Document](t, rec)
	assert.False(t, got.CanEdit)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"x"}`, f.reader).Code, "a member who may only read")

	assert.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"x"}`, f.member).Code, "the author")
	assert.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"y"}`, f.admin).Code, "a holder of iam:document.manage")

	assert.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"access":"edit"}`, f.member).Code)
	assert.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"z"}`, f.reader).Code, "now they may")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"access":"view"}`, f.reader).Code, "and still do not share it")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"access":"own"}`, f.member).Code)
}

func TestDocuments_ACanvasIsKeptAsPagesAndRefusedWhereItIsNone(t *testing.T) {
	f := newDocumentFixture(t)
	canvas := `garam-canvas 1\n# {\"id\":\"p1\",\"name\":\"Plan\"}\n{\"id\":\"a\",\"type\":\"rectangle\",\"x\":1,\"y\":2,\"width\":3,\"height\":4}\n`
	made := f.write(t, f.member, `{"title":"Plan","format":"canvas","content":"`+canvas+`"}`)
	assert.Equal(t, apigen.Canvas, made.Format)

	rec := f.do(t, "POST", f.path("/documents"), `{"title":"Bad","format":"canvas","content":"hello"}`, f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "line 1", "it names the line")
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"content":"garam-canvas 1\n"}`, f.member).Code, "an edit is read as a canvas too")
}

func TestDocuments_ARefusedDocumentIsKeptNowhere(t *testing.T) {
	f := newDocumentFixture(t)
	for name, body := range map[string]string{
		"no title":       `{"title":" ","format":"md","content":"x"}`,
		"unknown format": `{"title":"t","format":"pdf","content":"x"}`,
		"control":        `{"title":"t","format":"md","content":"a\u0000b"}`,
		"unknown access": `{"title":"t","format":"md","content":"x","access":"own"}`,
		"too large":      `{"title":"t","format":"md","content":"` + strings.Repeat("a", document.MaxContentBytes+1) + `"}`,
		"long title":     `{"title":"` + strings.Repeat("t", 201) + `","format":"md","content":"x"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", f.path("/documents"), body, f.member).Code, name)
	}
	assert.Empty(t, f.store.docs)
}

func TestDocuments_OnlyAMemberWithTheActionReadsAndWrites(t *testing.T) {
	f := newDocumentFixture(t)
	made := f.write(t, f.member, note)
	delete(f.allowed, permission{userGRNOf("reader-sub"), org.ActionDocumentWrite})
	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/documents"), "", f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/documents"), note, f.reader).Code, "reading is not writing")
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/documents/"+made.Id), `{"title":"x"}`, f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/document-folders"), `{"name":"x"}`, f.reader).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/documents/mine"), `{}`, f.reader).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/documents/no-such-document"), "", f.member).Code, "a document the organization does not have")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/documents"), "", f.nobody).Code, "a stranger reads none")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/documents/"+made.Id), "", f.nobody).Code)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", f.path("/documents"), "").Code)
}

// TestDocuments_AnotherOrganizationReadsAndWritesNothingOfThisOne holds
// the refusals between two organizations: a member of another
// organization holds every document action there and still reads,
// writes and lists nothing of this one, and cannot reach this
// organization's document through its own.
func TestDocuments_AnotherOrganizationReadsAndWritesNothingOfThisOne(t *testing.T) {
	f := newDocumentFixture(t)
	ours := f.write(t, f.member, note)
	folder := decodeBody[apigen.DocumentFolder](t, f.do(t, "POST", f.path("/document-folders"), `{"name":"private"}`, f.member))

	other := f.sessionCookieFor(t, "other-sub", "Other")
	theirs := createOrg(t, f.fixture, other, "globex")
	for _, action := range []string{org.ActionDocumentRead, org.ActionDocumentWrite, org.ActionDocumentManage} {
		f.allowed[permission{userGRNOf("other-sub"), action}] = true
	}
	own := "/orgs/" + theirs

	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/documents"), "", other).Code, "a non-member lists nothing here")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/documents/"+ours.Id), "", other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/documents"), note, other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "PATCH", f.path("/documents/"+ours.Id), `{"title":"mine"}`, other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", f.path("/document-folders"), "", other).Code)
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path("/documents/mine"), `{}`, other).Code)

	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", own+"/documents/"+ours.Id, "", other).Code, "this document is not theirs to read")
	assert.Equal(t, http.StatusNotFound, f.do(t, "PATCH", own+"/documents/"+ours.Id, `{"title":"mine"}`, other).Code, "nor to change, manager or not")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/documents", `{"title":"t","format":"md","content":"x","folder":"`+folder.Id+`"}`, other).Code, "nor to file into")
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", own+"/documents/mine", `{"folder":"`+folder.Id+`"}`, other).Code, "nor to move into")
	rec := f.do(t, "GET", own+"/documents", "", other)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DocumentList](t, rec).Documents, "their own list holds none of ours")
	rec = f.do(t, "GET", own+"/document-folders", "", other)
	assert.Empty(t, decodeBody[apigen.DocumentFolderList](t, rec).Folders)
	assert.Equal(t, "Release notes", f.store.docs[0].Title, "nothing was changed through the other organization")
}
