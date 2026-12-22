package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// uploadCowork keeps the parts sent by their length, and refuses what a
// test has it refuse.
type uploadCowork struct {
	*botCowork
	size    int64
	parts   []int
	refuses error
	pieces  iter.Seq2[[]byte, error]
	usage   document.FilesUsage
	held    *document.Holder
	asked   int
	panics  bool
}

func (s *uploadCowork) StartUpload(_ context.Context, _ grn.GRN, _ string, d document.UploadDraft) (document.Upload, error) {
	s.size = d.Size
	return s.now(), s.refuses
}

func (s *uploadCowork) now() document.Upload {
	return document.Upload{ID: anyUpload, Size: s.size, New: true, Parts: s.parts}
}

func (s *uploadCowork) Upload(context.Context, grn.GRN, string, string) (document.Upload, error) {
	return s.now(), nil
}

func (s *uploadCowork) PutUploadPart(_ context.Context, _ grn.GRN, _, _ string, part int, data []byte) error {
	if s.refuses != nil {
		return s.refuses
	}
	s.parts = append(s.parts, part)
	if n, _ := cowork.PieceLen(s.size, part); n != len(data) {
		return cowork.ErrUploadPart
	}
	return nil
}

func (s *uploadCowork) FinishUpload(context.Context, grn.GRN, string, string) (document.Node, error) {
	if s.panics {
		panic("finish")
	}
	return s.file(), nil
}

func (s *uploadCowork) CancelUpload(context.Context, grn.GRN, string, string) error { return nil }

func (s *uploadCowork) file() document.Node {
	return document.Node{ID: liveID, Title: "a.bin", Kind: document.NodeFile, Version: 3,
		File: &document.FileInfo{ID: anyUpload, Name: "a.bin", MediaType: "application/octet-stream", Bytes: int(s.size)}}
}

func (s *uploadCowork) File(_ context.Context, _ grn.GRN, _, _ string, version int) (document.File, error) {
	s.asked = version
	return document.File{Name: "a.bin", MediaType: "application/octet-stream", Size: s.size, Tag: anyUpload,
		Read: func(context.Context, int64, int64) iter.Seq2[[]byte, error] { return s.pieces }}, nil
}

func (s *uploadCowork) Usage(context.Context, grn.GRN) (int64, error) { return 7, nil }

func (s *uploadCowork) FilesUsage(context.Context, grn.GRN) (document.FilesUsage, error) {
	return s.usage, nil
}

func (s *uploadCowork) HoldPiece(way document.Way, org grn.GRN, by, owner string) (func(), error) {
	return s.held.Hold(way, org, by, owner)
}

func newUploadFixture(t *testing.T) (*registrationFixture, *uploadCowork, string) {
	t.Helper()
	f, pages, _, token := newBotCoworkFixture(t)
	store := &uploadCowork{botCowork: pages, held: document.NewHolder(1)}
	f.server.WithCowork(store)
	return f, store, token
}

func uploadProblem(t *testing.T, rec *httptest.ResponseRecorder) apigen.Error {
	t.Helper()
	var p apigen.Error
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p), rec.Body.String())
	return p
}

// TestCoworkUpload_ABotsWholeFileIsOneWrite sends 500 MiB in its 125
// parts with a bot's credential, whose sixty writes a minute one of them
// takes.
func TestCoworkUpload_ABotsWholeFileIsOneWrite(t *testing.T) {
	f, store, token := newUploadFixture(t)
	store.admits = 1
	const size = 500 << 20
	uploads := f.path("/cowork/uploads")
	rec := f.bearerDo(t, http.MethodPost, uploads, fmt.Sprintf(`{"name":"a.bin","size":%d}`, size), token)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	part := strings.Repeat("x", cowork.PieceSize)
	for i := range cowork.PieceCount(size) {
		rec = f.bearerDo(t, http.MethodPut, fmt.Sprintf("%s/%s/parts/%d", uploads, anyUpload, i), part, token)
		require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	}
	require.Len(t, store.parts, 125)
	rec = f.bearerDo(t, http.MethodGet, uploads+"/"+anyUpload, "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.bearerDo(t, http.MethodPost, uploads+"/"+anyUpload+"/finish", "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.bearerDo(t, http.MethodDelete, uploads+"/"+anyUpload, "", token)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Equal(t, 1, store.writes)
	rec = f.bearerDo(t, http.MethodPost, uploads, `{"name":"b.bin","size":1}`, token)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "the control: another start is another write")
}

// TestCoworkUpload_ARefusalSaysWhatAClientNeeds reads the status, the
// code and the numbers of each refusal of the store.
func TestCoworkUpload_ARefusalSaysWhatAClientNeeds(t *testing.T) {
	f, store, token := newUploadFixture(t)
	back := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	full := document.FilesFull(document.FilesUsage{Limit: 100, Used: 60, Reserved: 10, Returning: 25, ReturnsAt: &back})
	number := func(n int64) *int64 { return &n }
	for name, c := range map[string]struct {
		err    error
		status int
		reason string
		want   apigen.Error
		retry  string
	}{
		"no store":           {document.ErrFilesUnconfigured, 409, "cowork.files_unconfigured", apigen.Error{}, ""},
		"too large":          {document.TooLarge(500), 413, "cowork.file_size", apigen.Error{Limit: number(500)}, ""},
		"no room":            {full, 429, "cowork.files_full", apigen.Error{Left: number(5), Returning: number(25), ReturnsAt: &back}, ""},
		"twenty open":        {document.ErrUploads, 429, "cowork.uploads", apigen.Error{}, ""},
		"a store down":       {document.ErrFilesUnavailable, 503, "cowork.files_unavailable", apigen.Error{}, ""},
		"a part on its way":  {document.PartUnderWay(1500 * time.Millisecond), 409, "cowork.upload_part_busy", apigen.Error{}, "2"},
		"an unknown one":     {document.ErrUploadUnknown, 404, "cowork.upload_unknown", apigen.Error{}, ""},
		"an incomplete file": {document.ErrUploadIncomplete, 409, "cowork.upload_incomplete", apigen.Error{}, ""},
	} {
		store.refuses = c.err
		rec := f.bearerDo(t, http.MethodPost, f.path("/cowork/uploads"), `{"name":"a.bin","size":1}`, token)
		require.Equal(t, c.status, rec.Code, "%s: %s", name, rec.Body)
		got := uploadProblem(t, rec)
		require.NotNil(t, got.Reason, name)
		assert.Equal(t, c.reason, *got.Reason, name)
		assert.Equal(t, []any{c.want.Limit, c.want.Left, c.want.Returning, c.want.ReturnsAt}, []any{got.Limit, got.Left, got.Returning, got.ReturnsAt}, name)
		assert.Equal(t, c.retry, rec.Header().Get("Retry-After"), name)
	}
}

// TestCoworkUpload_NoMorePartsThanAProcessHolds takes the one place this
// process has for what is sent.
func TestCoworkUpload_NoMorePartsThanAProcessHolds(t *testing.T) {
	f, store, token := newUploadFixture(t)
	store.size = 1
	release, err := store.HoldPiece(document.Sending, grn.New(grn.RootOwner, "org", "elsewhere"), "someone", "someone")
	require.NoError(t, err)
	send := func() *httptest.ResponseRecorder {
		return f.bearerDo(t, http.MethodPut, f.path("/cowork/uploads/"+anyUpload+"/parts/0"), "x", token)
	}
	rec := send()
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))
	assert.Empty(t, store.parts)
	release()
	for range 3 {
		assert.Equal(t, http.StatusNoContent, send().Code, "each gives its place back")
	}
	store.refuses = document.ErrFilesUnavailable
	assert.Equal(t, http.StatusServiceUnavailable, send().Code)
	store.refuses = nil
	assert.Equal(t, http.StatusNoContent, send().Code, "a refused one too")
}

// TestCoworkUpload_AFinishGivesItsPlaceBackOnce ends an upload that
// succeeds and one that panics, with one place in this process.
func TestCoworkUpload_AFinishGivesItsPlaceBackOnce(t *testing.T) {
	f, store, token := newUploadFixture(t)
	finish := func() {
		f.bearerDo(t, http.MethodPost, f.path("/cowork/uploads/"+anyUpload+"/finish"), "", token)
	}
	onePlace := func(after string) {
		elsewhere := grn.New(grn.RootOwner, "org", "elsewhere")
		release, err := store.HoldPiece(document.Sending, elsewhere, "someone", "someone")
		require.NoError(t, err, after)
		defer release()
		_, err = store.HoldPiece(document.Sending, elsewhere, "another", "another")
		assert.Error(t, err, after)
	}
	finish()
	onePlace("a finish")
	store.panics = true
	assert.Panics(t, finish)
	onePlace("a finish that panicked")
}

// TestCoworkFile_AnAnswerThatBreaksEndsShort serves a file whose second
// piece is not read, over a connection.
func TestCoworkFile_AnAnswerThatBreaksEndsShort(t *testing.T) {
	f, store, _ := newUploadFixture(t)
	store.size = 8
	yields := func(items ...any) iter.Seq2[[]byte, error] {
		return func(yield func([]byte, error) bool) {
			for _, i := range items {
				err, _ := i.(error)
				data, _ := i.(string)
				if !yield([]byte(data), err) {
					return
				}
			}
		}
	}
	srv := httptest.NewServer(api.RecoverPanics(f.handler))
	defer srv.Close()
	get := func(query string) (int, string, error) {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/v1"+f.path("/cowork/nodes/"+liveID+"/file"+query), nil)
		require.NoError(t, err)
		req.AddCookie(f.member)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		return res.StatusCode, string(body), err
	}
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = true

	store.pieces = yields("half", "half")
	status, body, err := get("")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "halfhalf", body)
	status, _, _ = get("?version=2")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, 2, store.asked, "the store is asked for the version named")

	store.pieces = yields("half", document.ErrFilesUnavailable)
	status, body, err = get("")
	assert.Equal(t, http.StatusOK, status)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF, "the reader is told that it is not the whole")
	assert.Equal(t, "half", body)
	store.pieces = yields(document.ErrFilesUnavailable)
	status, _, _ = get("")
	assert.Equal(t, http.StatusServiceUnavailable, status, "a file not read at all is refused")
}

// flushes counts what has left an answer.
type flushes struct {
	*httptest.ResponseRecorder
	n int
}

func (f *flushes) Flush() { f.n++ }

// TestCoworkFile_APieceIsReadOnceTheOneBeforeHasLeft asks, as each piece
// is read, how many have left.
func TestCoworkFile_APieceIsReadOnceTheOneBeforeHasLeft(t *testing.T) {
	f, store, _ := newUploadFixture(t)
	store.size = 3
	rec := &flushes{ResponseRecorder: httptest.NewRecorder()}
	var left []int
	store.pieces = func(yield func([]byte, error) bool) {
		for range 3 {
			left = append(left, rec.n)
			if !yield([]byte("x"), nil) {
				return
			}
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1"+f.path("/cowork/nodes/"+liveID+"/file"), nil)
	req.AddCookie(f.member)
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = true
	f.handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []int{0, 1, 2}, left)
}

// deadlines keeps the time each write was given.
type deadlines struct {
	*httptest.ResponseRecorder
	writes []time.Time
}

func (d *deadlines) SetWriteDeadline(by time.Time) error {
	if !by.IsZero() {
		d.writes = append(d.writes, by)
	}
	return nil
}

// TestCoworkFile_ADownloadHasOneEndHoweverSlowlyItIsTaken takes a short
// file in three pieces: no piece gives the answer longer than it had.
func TestCoworkFile_ADownloadHasOneEndHoweverSlowlyItIsTaken(t *testing.T) {
	f, store, _ := newUploadFixture(t)
	store.size = 3
	store.pieces = func(yield func([]byte, error) bool) {
		for range 3 {
			time.Sleep(time.Millisecond)
			if !yield([]byte("x"), nil) {
				return
			}
		}
	}
	rec := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodGet, "/v1"+f.path("/cowork/nodes/"+liveID+"/file"), nil)
	req.AddCookie(f.member)
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = true
	began := time.Now()
	f.handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, rec.writes, 3)
	for _, by := range rec.writes {
		assert.Equal(t, rec.writes[0], by)
	}
	assert.WithinDuration(t, began.Add(time.Minute), rec.writes[0], 10*time.Second)
}

// TestCoworkFile_WhoAsksIsDecidedOnEveryRequest downloads with a bot's
// credential, then takes its access away, and then moves the file into
// another bot's memory.
func TestCoworkFile_WhoAsksIsDecidedOnEveryRequest(t *testing.T) {
	f, store, token := newUploadFixture(t)
	store.size = 4
	store.pieces = func(yield func([]byte, error) bool) { yield([]byte("data"), nil) }
	other, _ := f.activeBot(t)
	at := f.path("/cowork/nodes/" + liveID + "/file")

	rec := f.bearerDo(t, http.MethodGet, at, "", token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "data", rec.Body.String())

	var taken []permission
	for p := range f.allowed {
		if p.action == org.ActionDocumentRead {
			taken = append(taken, p)
			delete(f.allowed, p)
		}
	}
	rec = f.bearerDo(t, http.MethodGet, at, "", token)
	assert.Equal(t, http.StatusNotFound, rec.Code, "the next request is refused")

	for _, p := range taken {
		f.allowed[p] = true
	}
	rec = f.bearerDo(t, http.MethodGet, at, "", token)
	require.Equal(t, http.StatusOK, rec.Code, "the control: given back")
	store.memory[liveID] = other.Grn
	rec = f.bearerDo(t, http.MethodGet, at, "", token)
	assert.Equal(t, http.StatusNotFound, rec.Code, "another bot's memory")
}

// TestCoworkFile_ADownloadTakesAPlaceOfItsCallerAndTheirOwner counts,
// while a file is sent, the places left to whoever answers for the
// caller.
func TestCoworkFile_ADownloadTakesAPlaceOfItsCallerAndTheirOwner(t *testing.T) {
	f, store, token := newUploadFixture(t)
	store.size = 4
	at := f.path("/cowork/nodes/" + liveID + "/file")
	elsewhere := grn.New(grn.RootOwner, "org", "elsewhere")
	member := userGRNOf("member-sub").String()
	left := -1
	store.pieces = func(yield func([]byte, error) bool) {
		var held []func()
		for {
			release, err := store.held.Hold(document.Receiving, elsewhere, member, member)
			if err != nil {
				break
			}
			held = append(held, release)
		}
		left = len(held)
		for _, release := range held {
			release()
		}
		yield([]byte("data"), nil)
	}
	for who, get := range map[string]func() *httptest.ResponseRecorder{
		"the member":       func() *httptest.ResponseRecorder { return f.do(t, http.MethodGet, at, "", f.member) },
		"the member's bot": func() *httptest.ResponseRecorder { return f.bearerDo(t, http.MethodGet, at, "", token) },
	} {
		store.held = document.NewHolder(document.MaxPiecesHeld)
		left = -1
		rec := get()
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", who, rec.Body.String())
		assert.Equal(t, document.MaxPiecesOfCaller-1, left, "%s: one place is the download's", who)
	}

	for range document.MaxPiecesOfCaller {
		_, err := store.held.Hold(document.Receiving, elsewhere, member, member)
		require.NoError(t, err)
	}
	rec := f.bearerDo(t, http.MethodGet, at, "", token)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "the owner's share is the bot's too")
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))
}

// TestCoworkFile_AHeadReadsNoPiece asks what a download would say.
func TestCoworkFile_AHeadReadsNoPiece(t *testing.T) {
	f, store, token := newUploadFixture(t)
	store.size = 4
	store.pieces = func(func([]byte, error) bool) { t.Error("a piece was read") }
	for _, ranged := range []string{"", "bytes=0-0"} {
		req := httptest.NewRequest(http.MethodHead, "/v1"+f.path("/cowork/nodes/"+liveID+"/file"), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Range", ranged)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code, ranged)
		assert.Equal(t, "4", rec.Header().Get("Content-Length"), ranged)
		assert.NotEmpty(t, rec.Header().Get("ETag"), ranged)
		assert.Empty(t, rec.Body.Bytes(), ranged)
	}
}
