package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	mathrand "math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/blob/s3"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const pieceSize = cowork.PieceSize

func filesIn(store blob.Store) documentpg.Files {
	return documentpg.Files{Store: store, FileLimit: 64 << 20, FilesLimit: 1 << 30, Keep: 7 * 24 * time.Hour}
}

// fileStoreAt is the stack's store of objects under prefix.
func fileStoreAt(prefix string) (*s3.Store, error) {
	return s3.New(s3.Config{
		Endpoint: os.Getenv("GARAM_TEST_S3_ENDPOINT"), Region: "us-east-1", Bucket: "garam-cowork", Prefix: prefix,
		AccessKey: "garam", SecretKey: "garam-local-store",
	})
}

// newFileStore is fileStoreAt a prefix no other test has.
func newFileStore(t *testing.T) *s3.Store {
	t.Helper()
	require.NotEmpty(t, os.Getenv("GARAM_TEST_S3_ENDPOINT"), "GARAM_TEST_S3_ENDPOINT is not set; run `make db-up integration`")
	store, err := fileStoreAt("upload/" + rand.Text() + "/")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Delete(context.Background(), objects(t, store)) })
	return store
}

func objects(t *testing.T, store blob.Store) []string {
	t.Helper()
	names := []string{}
	for o, err := range store.List(context.Background()) {
		require.NoError(t, err)
		names = append(names, o.Name)
	}
	return names
}

// watchedStore calls what a test sets around each call to a store.
type watchedStore struct {
	blob.Store
	put func(name string, data []byte, put func() error) error
	// refuse fails every deletion while it is set.
	refuse atomic.Bool
	gone   func(names []string)
	gets   atomic.Int64
}

func (s *watchedStore) Put(ctx context.Context, name string, data []byte) error {
	put := func() error { return s.Store.Put(ctx, name, data) }
	if s.put == nil {
		return put()
	}
	return s.put(name, data, put)
}

func (s *watchedStore) Get(ctx context.Context, name string) ([]byte, error) {
	s.gets.Add(1)
	return s.Store.Get(ctx, name)
}

func (s *watchedStore) Delete(ctx context.Context, names []string) error {
	if s.refuse.Load() {
		return errorx.New(errorx.KindUnavailable, "the store refuses")
	}
	err := s.Store.Delete(ctx, names)
	if err == nil && s.gone != nil {
		s.gone(names)
	}
	return err
}

// uploadWorld is an organization whose files go to store.
type uploadWorld struct {
	registrationWorld
	store *documentpg.Store
	ada   string
}

func newUploadWorld(t *testing.T, name string, files documentpg.Files) uploadWorld {
	t.Helper()
	w := newRegistrationWorld(t, name)
	return uploadWorld{w, documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).WithFiles(files), w.owner.String()}
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func partOf(data []byte, n int) []byte {
	return data[n*pieceSize : min(len(data), (n+1)*pieceSize)]
}

func sendParts(store *documentpg.Store, org grn.GRN, by, id string, data []byte) error {
	for i := range cowork.PieceCount(int64(len(data))) {
		if err := store.PutUploadPart(context.Background(), org, by, id, i, partOf(data, i)); err != nil {
			return err
		}
	}
	return nil
}

// uploadFile sends a whole file as by and answers its page.
func uploadFile(t *testing.T, store *documentpg.Store, org grn.GRN, by string, d document.UploadDraft, data []byte) document.Node {
	t.Helper()
	ctx := context.Background()
	d.Size = int64(len(data))
	u, err := store.StartUpload(ctx, org, by, d)
	require.NoError(t, err)
	require.NoError(t, sendParts(store, org, by, u.ID, data))
	n, err := store.FinishUpload(ctx, org, by, u.ID)
	require.NoError(t, err)
	return n
}

func fileBytes(t *testing.T, store *documentpg.Store, org grn.GRN, id string) []byte {
	t.Helper()
	f, err := store.File(context.Background(), org, id, "", 0)
	require.NoError(t, err)
	out := []byte{}
	for data, err := range f.Read(context.Background(), 0, f.Size-1) {
		require.NoError(t, err)
		out = append(out, data...)
	}
	return out
}

// clear runs one pass of the clearing, which is over once the pass it
// began has ended.
func (w uploadWorld) clear(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.store.ClearFiles(ctx, time.Hour) }()
	due := func() int {
		return countRows(t, w.pool, `SELECT (SELECT count(*) FROM cowork_object_deletions WHERE due_from <= now() - CASE WHEN of_page THEN interval '7 days' ELSE '0' END)
			+ (SELECT count(*) FROM cowork_blobs WHERE state = 'uploading' AND expires_at <= now())`)
	}
	assert.Eventually(t, func() bool { return due() == 0 }, 20*time.Second, 5*time.Millisecond, "the clearing leaves nothing that is due")
	cancel()
	<-done
}

func (w uploadWorld) usage(t *testing.T) document.FilesUsage {
	t.Helper()
	u, err := w.store.FilesUsage(context.Background(), w.org)
	require.NoError(t, err)
	return u
}

// later moves everything that waits for a time by d.
func (w uploadWorld) later(t *testing.T, d time.Duration) {
	t.Helper()
	for _, sql := range []string{
		`UPDATE cowork_blobs SET expires_at = expires_at - make_interval(secs => $1)`,
		`UPDATE cowork_blob_pieces SET writing_until = writing_until - make_interval(secs => $1)`,
		`UPDATE cowork_object_deletions SET due_from = due_from - make_interval(secs => $1)`,
	} {
		execSQL(t, w.pool, sql, d.Seconds())
	}
}

// known are the objects the database names, for a piece or to delete.
func known(t *testing.T, p *pgxpool.Pool) []string {
	t.Helper()
	rows, err := p.Query(context.Background(), `SELECT object_id::text FROM cowork_blob_pieces UNION ALL SELECT object_id::text FROM cowork_object_deletions`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

// TestCoworkUpload_AnInterruptedOneIsResumedAndFinished sends the parts
// of a file over HTTP out of order and in two goes.
func TestCoworkUpload_AnInterruptedOneIsResumedAndFinished(t *testing.T) {
	h := newCoworkHTTP(t)
	h.store.WithFiles(filesIn(newFileStore(t)))
	data := randomBytes(2*pieceSize + 5)
	const uploads = "/v1/orgs/acme/cowork/uploads"
	parent := h.page("Papers", "page")
	status, _, u := h.do("ada", http.MethodPost, uploads, map[string]any{"name": "scan.bin", "size": len(data), "parent": parent["id"]})
	require.Equal(t, http.StatusCreated, status, u)
	assert.EqualValues(t, pieceSize, u["partSize"])
	at := uploads + "/" + fmt.Sprint(u["id"])
	part := func(who string, n int, body []byte) (int, map[string]any) {
		status, _, out := h.do(who, http.MethodPut, fmt.Sprintf("%s/parts/%d", at, n), body)
		return status, out
	}
	for _, n := range []int{2, 0} {
		status, out := part("ada", n, partOf(data, n))
		require.Equal(t, http.StatusNoContent, status, out)
	}
	for name, c := range map[string]struct {
		n    int
		body []byte
	}{"a short part": {1, data[:10]}, "a long last one": {2, data[:6]}, "a number past the last": {3, data[:5]}, "one below 0": {-1, data[:5]}} {
		status, out := part("ada", c.n, c.body)
		assert.Equal(t, http.StatusBadRequest, status, name)
		assert.Equal(t, "cowork.upload_part", out["reason"], name)
	}
	status, _, out := h.do("ada", http.MethodPost, at+"/finish", nil)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, "cowork.upload_incomplete", out["reason"])
	h.member("cy")
	for method, who := range map[string]string{http.MethodGet: "bob", http.MethodDelete: "cy"} {
		status, _, out = h.do(who, method, at, nil)
		assert.Equal(t, http.StatusNotFound, status, "an upload is its starter's alone")
		assert.Equal(t, "cowork.upload_unknown", out["reason"])
	}

	status, _, held := h.do("ada", http.MethodGet, at, nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []any{0.0, 2.0}, held["parts"], "what is there is told, so the rest alone is sent")
	status, out = part("ada", 1, partOf(data, 1))
	require.Equal(t, http.StatusNoContent, status, out)
	status, _, page := h.do("ada", http.MethodPost, at+"/finish", nil)
	require.Equal(t, http.StatusOK, status, page)
	assert.Equal(t, "scan.bin", page["title"])
	assert.Equal(t, "file", page["kind"])
	assert.Equal(t, parent["id"], page["parent"])
	assert.Equal(t, map[string]any{"mediaType": "application/octet-stream", "bytes": float64(len(data)), "name": "scan.bin"}, page["file"])
	status, _, again := h.do("ada", http.MethodPost, at+"/finish", nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, page["id"], again["id"], "asked again, it is the same page")
	acme := orgRootGRN("acme")
	assert.True(t, bytes.Equal(data, fileBytes(t, h.store, acme, fmt.Sprint(page["id"]))))

	status, header, _ := h.do("bob", http.MethodGet, "/v1/orgs/acme/cowork/nodes/"+fmt.Sprint(page["id"])+"/file", nil)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, fmt.Sprint(len(data)), header.Get("Content-Length"))
	assert.Equal(t, "attachment; filename=scan.bin", header.Get("Content-Disposition"))
	status, _, out = h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/pages/"+fmt.Sprint(page["id"])+"/file/view", nil)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, "cowork.view_unconfigured", out["reason"])
	status, _, usage := h.do("ada", http.MethodGet, "/v1/orgs/acme/cowork/usage", nil)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, map[string]any{
		"available": true, "used": float64(len(data)), "reserved": 0.0, "returning": 0.0, "limit": float64(1 << 30), "fileLimit": float64(64 << 20),
	}, usage["files"])
}

// TestCoworkUpload_OfTwoForTheLastRoomOneIsTaken starts two at once
// again and again, with room for one.
func TestCoworkUpload_OfTwoForTheLastRoomOneIsTaken(t *testing.T) {
	files := filesIn(memory.New())
	files.FilesLimit = 150
	w := newUploadWorld(t, "uploadrace", files)
	uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "kept.bin"}, randomBytes(30))
	for range 40 {
		type answer struct {
			u   document.Upload
			by  string
			err error
		}
		answers := make([]answer, 2)
		var both sync.WaitGroup
		start := make(chan struct{})
		for i, by := range []string{w.ada, w.sender.String()} {
			both.Go(func() {
				<-start
				u, err := w.store.StartUpload(context.Background(), w.org, by, document.UploadDraft{Name: "a.bin", Size: 100})
				answers[i] = answer{u, by, err}
			})
		}
		close(start)
		both.Wait()
		won := slices.IndexFunc(answers, func(a answer) bool { return a.err == nil })
		require.GreaterOrEqual(t, won, 0, "one of the two is taken: %v", answers)
		var full *document.FilesFullError
		require.ErrorAs(t, answers[1-won].err, &full, "and the other refused")
		assert.EqualValues(t, 20, full.Usage.Left())
		require.NoError(t, w.store.CancelUpload(context.Background(), w.org, answers[won].by, answers[won].u.ID))
	}
}

// uploadChild is the environment that makes this test binary the
// process TestCoworkUpload_AKilledProcessLeavesNoUnknownObject kills:
// the prefix of its store, its organization and who sends.
const uploadChild = "GARAM_TEST_UPLOAD_CHILD"

// sendUntilKilled sends one part of an upload over and over, and says
// on its output when a send begins and when the store has it.
func sendUntilKilled(t *testing.T, told string) {
	said := strings.Split(told, " ")
	require.Len(t, said, 3)
	ctx := context.Background()
	p, err := pgxpool.New(ctx, os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	held, err := fileStoreAt(said[0])
	require.NoError(t, err)
	watched := &watchedStore{Store: held, put: func(name string, _ []byte, put func() error) error {
		fmt.Println("putting", name)
		defer fmt.Println("put", name)
		return put()
	}}
	org, err := grn.Parse(said[1])
	require.NoError(t, err)
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(watched))
	u, err := store.StartUpload(ctx, org, said[2], document.UploadDraft{Name: "killed.bin", Size: 2 * pieceSize})
	require.NoError(t, err)
	data := randomBytes(pieceSize)
	for i := 0; ; i++ {
		require.NoError(t, store.PutUploadPart(ctx, org, said[2], u.ID, i%2, data))
	}
}

// relayToStore stands between a process and the store of objects.
// What reached it whole it carries to the store though the process is
// gone, and settled waits until the store has answered all of it: a
// store goes on with a call whose caller died, for as long as it takes.
func relayToStore(t *testing.T) (endpoint string, settled func()) {
	t.Helper()
	store := os.Getenv("GARAM_TEST_S3_ENDPOINT")
	const marker = "/settled"
	var mu sync.Mutex
	open := map[net.Conn]bool{}
	relay := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == marker {
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return // the process died before it had sent it all
		}
		// Not under the request's context, which ends with the process.
		out, err := http.NewRequest(r.Method, store+r.URL.RequestURI(), bytes.NewReader(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		out.Header, out.Host = r.Header.Clone(), r.Host // as it was signed
		out.Header.Del("Expect")
		res, err := http.DefaultTransport.RoundTrip(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = res.Body.Close() }()
		maps.Copy(w.Header(), res.Header)
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
	}))
	relay.Config.ConnState = func(c net.Conn, state http.ConnState) {
		mu.Lock()
		defer mu.Unlock()
		if state == http.StateClosed || state == http.StateHijacked {
			delete(open, c)
		} else {
			open[c] = true
		}
	}
	relay.Start()
	t.Cleanup(relay.Close)
	return relay.URL, func() {
		t.Helper()
		// Connections are accepted in the order they were made, so once
		// one made now is served, every one made before is counted.
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
		res, err := client.Get(relay.URL + marker)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		require.Eventually(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(open) == 0
		}, time.Minute, 5*time.Millisecond, "the store answers what it was sent")
	}
}

// TestCoworkUpload_AKilledProcessLeavesNoUnknownObject kills a process
// of its own with SIGKILL while it sends a part: before the store has
// it, right after, and at any moment. Every object is named by a row,
// and the clearing leaves none.
func TestCoworkUpload_AKilledProcessLeavesNoUnknownObject(t *testing.T) {
	// The process killed is this test, told so: a test of its own would
	// be one the shards report as never run.
	if told := os.Getenv(uploadChild); told != "" {
		sendUntilKilled(t, told)
		return
	}
	prefix := "upload/" + rand.Text() + "/"
	held, err := fileStoreAt(prefix)
	require.NoError(t, err)
	w := newUploadWorld(t, "uploadkill", filesIn(held))
	endpoint, settled := relayToStore(t)
	killed := "killed-" + rand.Text()
	stored := 0
	for round := range 12 {
		child := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		child.Env = append(os.Environ(), "GARAM_TEST_S3_ENDPOINT="+endpoint, "PGAPPNAME="+killed,
			uploadChild+"="+strings.Join([]string{prefix, w.org.String(), w.ada}, " "))
		out, err := child.StdoutPipe()
		require.NoError(t, err)
		var problems bytes.Buffer
		child.Stderr = &problems
		require.NoError(t, child.Start())
		wait := []string{"putting ", "put ", "putting "}[round%3]
		lines, seen := bufio.NewScanner(out), 0
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), wait) {
				if seen++; seen > round/3 {
					break
				}
			}
		}
		require.Greater(t, seen, round/3, "the process sent: %s", &problems)
		if round%3 == 2 {
			time.Sleep(time.Duration(mathrand.IntN(60)) * time.Millisecond)
		}
		require.NoError(t, child.Process.Kill())
		var ended *exec.ExitError
		require.ErrorAs(t, child.Wait(), &ended)
		require.Equal(t, -1, ended.ExitCode(), "it was killed and did not end")

		// What the database and the store had begun is still carried out.
		require.Eventually(t, func() bool {
			return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity WHERE application_name = $1`, killed) == 0
		}, time.Minute, 5*time.Millisecond, "the database ends what the process had sent it")
		settled()
		there := objects(t, held)
		stored += len(there)
		assert.Subset(t, known(t, w.pool), there, "round %d: every object is named by a row", round)
		w.later(t, 25*time.Hour)
		w.clear(t)
		assert.Empty(t, objects(t, held), "round %d", round)
		assert.Empty(t, known(t, w.pool), "round %d", round)
		assert.Zero(t, w.usage(t).Reserved)
	}
	assert.Positive(t, stored, "the control: killed, some left an object")
}

// TestCoworkUpload_SendingAndDeletingFillsTheOrganizationsOwnRoom
// uploads and purges until it is refused, and has the room back once
// the store has deleted what was purged.
func TestCoworkUpload_SendingAndDeletingFillsTheOrganizationsOwnRoom(t *testing.T) {
	ctx := context.Background()
	held := &watchedStore{Store: memory.New()}
	files := filesIn(held)
	files.FilesLimit = 350
	w := newUploadWorld(t, "uploadpurge", files)
	sent := 0
	var full *document.FilesFullError
	for range 10 {
		u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "a.bin", Size: 100})
		if errors.As(err, &full) {
			break
		}
		require.NoError(t, err)
		require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, randomBytes(100)))
		n, err := w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
		require.NoError(t, err)
		_, err = w.store.TrashNode(ctx, w.org, w.ada, n.ID, nil)
		require.NoError(t, err)
		require.NoError(t, w.store.PurgeNode(ctx, w.org, w.ada, n.ID, true, nil))
		_, err = w.store.File(ctx, w.org, n.ID, "", 0)
		require.ErrorIs(t, err, document.ErrUnknownNode)
		sent++
		w.clear(t)
	}
	require.NotNil(t, full, "it stops at the limit")
	assert.Equal(t, 3, sent)
	assert.EqualValues(t, 50, full.Usage.Left())
	assert.EqualValues(t, 300, full.Usage.Returning)
	require.NotNil(t, full.Usage.ReturnsAt)
	assert.WithinDuration(t, time.Now().Add(7*24*time.Hour), *full.Usage.ReturnsAt, time.Minute)
	assert.Len(t, objects(t, held), 3, "what was a page's stays for a database restored")

	w.later(t, 8*24*time.Hour)
	held.refuse.Store(true)
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	w.store.ClearFiles(ctx, 50*time.Millisecond)
	assert.EqualValues(t, 300, w.usage(t).Returning, "the room is back only once the store says it is gone")
	held.refuse.Store(false)
	w.clear(t)
	assert.Empty(t, objects(t, held))
	assert.Zero(t, w.usage(t).Returning)
	assert.EqualValues(t, 350, w.usage(t).Left())
}

// TestCoworkUpload_WhatTheStoreHoldsStaysWithinTheLimit starts, sends,
// sends again and cancels from several sides at once, with a store that
// fails now and then, and reads at every put how much it holds.
func TestCoworkUpload_WhatTheStoreHoldsStaysWithinTheLimit(t *testing.T) {
	ctx := context.Background()
	const limit, size = 3000, 1000
	var mu sync.Mutex
	holds, most, puts := map[string]int{}, 0, 0
	held := &watchedStore{Store: memory.New()}
	held.put = func(name string, data []byte, put func() error) error {
		mu.Lock()
		// Counted at its start: from there the store may have it.
		holds[name] = len(data) - sealedBy
		total := 0
		for _, n := range holds {
			total += n
		}
		most, puts = max(most, total), puts+1
		fails := puts%7 == 0
		mu.Unlock()
		if err := put(); err != nil || !fails {
			return err
		}
		return errorx.New(errorx.KindUnavailable, "the answer was lost")
	}
	held.gone = func(names []string) {
		mu.Lock()
		defer mu.Unlock()
		for _, name := range names {
			delete(holds, name)
		}
	}
	files := filesIn(held)
	files.FilesLimit = limit
	w := newUploadWorld(t, "uploadresend", files)
	var all sync.WaitGroup
	refused := atomic.Int64{}
	for i := range 6 {
		// Each is their own, so the room is what they meet and not the
		// share of one.
		by := grn.New(grn.RootOwner, user.ServiceType, "sender"+strconv.Itoa(i)).String()
		all.Go(func() {
			for range 40 {
				u, err := w.store.StartUpload(ctx, w.org, by, document.UploadDraft{Name: "a.bin", Size: size})
				if errorx.IsKind(err, errorx.KindResourceExhausted) {
					refused.Add(1)
					// What a lost answer left waits for its time.
					execSQL(t, w.pool, `UPDATE cowork_object_deletions SET due_from = now() WHERE due_from > now()`)
					continue
				}
				if !assert.NoError(t, err) {
					return
				}
				for range 1 + mathrand.IntN(4) {
					err := w.store.PutUploadPart(ctx, w.org, by, u.ID, 0, randomBytes(size))
					var retry *document.RetryError
					if err != nil && !errors.Is(err, document.ErrFilesUnavailable) && !errors.As(err, &retry) {
						t.Errorf("a part: %v", err)
					}
					execSQL(t, w.pool, `UPDATE cowork_blob_pieces SET writing_until = now() WHERE blob_id = $1`, u.ID)
				}
				if err := w.store.CancelUpload(ctx, w.org, by, u.ID); err != nil {
					t.Errorf("a cancel: %v", err)
				}
			}
		})
	}
	all.Wait()
	assert.LessOrEqual(t, most, limit)
	assert.Greater(t, most, limit-size, "the control: the room was full at times")
	assert.Positive(t, refused.Load(), "and refused")
	w.later(t, 25*time.Hour)
	w.clear(t)
	assert.Empty(t, objects(t, held))
}

// sealedBy is what sealing adds to a piece.
var sealedBy = func() int {
	sealed, err := cowork.SealPiece(cowork.NewFileKey(), cowork.Piece{File: "f", Size: 1, Object: "o"}, []byte{1})
	if err != nil {
		panic(err)
	}
	return len(sealed) - 1
}()

// TestCoworkUpload_AFullOrganizationResumesWhatItStarted fills the last
// room with an upload, breaks it off and goes on.
func TestCoworkUpload_AFullOrganizationResumesWhatItStarted(t *testing.T) {
	ctx := context.Background()
	held := &watchedStore{Store: memory.New()}
	files := filesIn(held)
	data := randomBytes(pieceSize + 100)
	files.FilesLimit = int64(len(data))
	w := newUploadWorld(t, "uploadfull", files)
	u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "a.bin", Size: files.FilesLimit})
	require.NoError(t, err)
	require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, partOf(data, 0)))
	_, err = w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "b.bin", Size: 1})
	var full *document.FilesFullError
	require.ErrorAs(t, err, &full, "the organization is full")
	assert.Nil(t, full.Usage.ReturnsAt)

	held.put = func(string, []byte, func() error) error { return errorx.New(errorx.KindUnavailable, "cut") }
	assert.ErrorIs(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 1, partOf(data, 1)), document.ErrFilesUnavailable)
	held.put = nil
	var retry *document.RetryError
	require.ErrorAs(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 1, partOf(data, 1)), &retry,
		"a send that may still arrive is waited for")
	assert.Greater(t, retry.After, 30*time.Second)
	execSQL(t, w.pool, `UPDATE cowork_blob_pieces SET writing_until = now()`)
	require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 1, partOf(data, 1)))
	held.refuse.Store(true)
	assert.ErrorIs(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, partOf(data, 0)), document.ErrFilesUnavailable,
		"no part is stored beside the one it replaces")
	assert.Len(t, objects(t, held), 2)
	held.refuse.Store(false)
	require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, partOf(data, 0)), "and may be sent again at once")
	n, err := w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(data, fileBytes(t, w.store, w.org, n.ID)))
	assert.Len(t, objects(t, held), 2)
}

// TestCoworkUpload_NothingIsStoredInPlaintext reads every object and
// every row of a file whose bytes and name are the same words over and
// over.
func TestCoworkUpload_NothingIsStoredInPlaintext(t *testing.T) {
	ctx := context.Background()
	held := newFileStore(t)
	w := newUploadWorld(t, "uploadplain", filesIn(held))
	data := bytes.Repeat([]byte(secret+" "), (pieceSize+4096)/(len(secret)+1))
	n := uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: secret + ".md"}, data)
	assert.Equal(t, "text/markdown", n.File.MediaType)
	names := objects(t, held)
	require.Len(t, names, 2)
	for _, name := range names {
		sealed, err := held.Get(ctx, name)
		require.NoError(t, err)
		assert.False(t, bytes.Contains(sealed, []byte(secret)), "an object holds what the file says")
		assert.NotContains(t, []string{n.ID, n.File.ID}, name, "nor is it named by its page or file")
	}
	assert.Empty(t, found(t, w.pool, secret))
	assert.Empty(t, found(t, w.pool, "text/markdown"), "its type is sealed too")
	assert.Contains(t, string(fileBytes(t, w.store, w.org, n.ID)), secret, "the control: it reads")
}

// rotated gives the organization a new key and seals its rows under it,
// and lets the old version go where nothing is under it.
func (w uploadWorld) rotated(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	keys, err := w.store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := w.store.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, w.store.Seal(ctx))
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes'`)
	require.NoError(t, w.store.Seal(ctx))
}

// TestCoworkUpload_ARotationMovesNoObjectAndLosesNoFile rotates the
// key while a file is a page's and another is being sent.
func TestCoworkUpload_ARotationMovesNoObjectAndLosesNoFile(t *testing.T) {
	ctx := context.Background()
	held := newFileStore(t)
	w := newUploadWorld(t, "uploadrotate", filesIn(held))
	data := randomBytes(pieceSize + 9)
	n := uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "a.bin"}, data)
	u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "b.bin", Size: int64(len(data))})
	require.NoError(t, err)
	require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, partOf(data, 0)))
	content := func() map[string]string {
		out := map[string]string{}
		for _, name := range objects(t, held) {
			b, err := held.Get(ctx, name)
			require.NoError(t, err)
			out[name] = string(b)
		}
		return out
	}
	before := content()
	require.Len(t, before, 3)

	_, err = w.pool.Exec(ctx, `DELETE FROM cowork_space_keys WHERE version = 1`)
	var refused *pgconn.PgError
	require.ErrorAs(t, err, &refused, "a version a file is under is not deleted")
	assert.Equal(t, "cowork_blobs_space_key_fkey", refused.ConstraintName)

	w.rotated(t)
	require.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE version = 1`), "the old version is gone")
	assert.Equal(t, 2, underVersion(t, w.pool, "cowork_blobs", 2))
	assert.True(t, maps.Equal(before, content()), "no object was touched")
	// A process that opened neither key before.
	fresh := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(held))
	assert.True(t, bytes.Equal(data, fileBytes(t, fresh, w.org, n.ID)))

	require.NoError(t, fresh.PutUploadPart(ctx, w.org, w.ada, u.ID, 1, partOf(data, 1)))
	w.rotated(t)
	late, err := fresh.FinishUpload(ctx, w.org, w.ada, u.ID)
	require.NoError(t, err)
	w.rotated(t)
	assert.True(t, bytes.Equal(data, fileBytes(t, documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(held)), w.org, late.ID)))
}

// TestCoworkUpload_AnOrganizationsObjectsOutliveIt deletes an
// organization with a file and an upload under way.
func TestCoworkUpload_AnOrganizationsObjectsOutliveIt(t *testing.T) {
	ctx := context.Background()
	held := memory.New()
	w := newUploadWorld(t, "uploadorg", filesIn(held))
	uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "a.bin"}, randomBytes(pieceSize+1))
	u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "b.bin", Size: 5})
	require.NoError(t, err)
	require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, randomBytes(5)))
	require.NoError(t, deleteOrg(ctx, w.orgs, w.org))
	for _, table := range []string{"cowork_space_keys", "cowork_blobs", "cowork_blob_pieces", "cowork_nodes"} {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table), table)
	}
	assert.ElementsMatch(t, objects(t, held), known(t, w.pool))
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM cowork_object_deletions WHERE of_page AND org_grn = $1`, w.org.String()))
	w.clear(t)
	assert.Len(t, objects(t, held), 2, "the upload's went at once, and a page's wait their days")
	w.later(t, 8*24*time.Hour)
	w.clear(t)
	assert.Empty(t, objects(t, held))
}

// TestCoworkUpload_ACancelThatOvertakesAPutLeavesNoObject cancels while
// the store is storing a part, which ends after the clearing looked.
func TestCoworkUpload_ACancelThatOvertakesAPutLeavesNoObject(t *testing.T) {
	ctx := context.Background()
	held := &watchedStore{Store: memory.New()}
	w := newUploadWorld(t, "uploadovertake", filesIn(held))
	for name, kept := range map[string]bool{"a part sent first": false, "a part sent again": true} {
		t.Run(name, func(t *testing.T) {
			u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "a.bin", Size: 5})
			require.NoError(t, err)
			if kept {
				require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, randomBytes(5)))
			}
			begun, goOn := make(chan struct{}), make(chan struct{})
			held.put = func(_ string, _ []byte, put func() error) error { close(begun); <-goOn; return put() }
			sent := make(chan error, 1)
			go func() { sent <- w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, randomBytes(5)) }()
			<-begun
			require.NoError(t, w.store.CancelUpload(ctx, w.org, w.ada, u.ID))
			w.clear(t)
			require.Len(t, known(t, w.pool), 1, "the object that may still arrive stays listed")
			assert.EqualValues(t, 5, w.usage(t).Returning, "and counted")
			close(goOn)
			assert.ErrorIs(t, <-sent, document.ErrUploadUnknown)
			held.put = nil
			require.Len(t, objects(t, held), 1, "the control: it arrived after the cancel")
			w.later(t, 2*time.Minute)
			w.clear(t)
			assert.Empty(t, objects(t, held))
			assert.Empty(t, known(t, w.pool))
		})
	}
}

// TestCoworkUpload_WhoLostAccessSendsNoMore takes a member out of the
// organization between two parts.
func TestCoworkUpload_WhoLostAccessSendsNoMore(t *testing.T) {
	h := newCoworkHTTP(t)
	h.store.WithFiles(filesIn(memory.New()))
	const uploads = "/v1/orgs/acme/cowork/uploads"
	status, _, u := h.do("bob", http.MethodPost, uploads, map[string]any{"name": "a.bin", "size": pieceSize + 1})
	require.Equal(t, http.StatusCreated, status, u)
	at := uploads + "/" + fmt.Sprint(u["id"])
	status, _, out := h.do("bob", http.MethodPut, at+"/parts/0", randomBytes(pieceSize))
	require.Equal(t, http.StatusNoContent, status, out)
	execSQL(t, pooled(t), `DELETE FROM org_members WHERE user_grn = 'grn:root/iam/user/bob'`)
	for path, method := range map[string]string{"/parts/1": http.MethodPut, "/finish": http.MethodPost, "": http.MethodGet} {
		var body any
		if method == http.MethodPut {
			body = randomBytes(1)
		}
		status, _, out = h.do("bob", method, at+path, body)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, "%s %s: %v", method, path, out)
		assert.NotEqual(t, "cowork.upload_unknown", out["reason"], "refused for who asks")
	}
	assert.Equal(t, 1, countRows(t, pooled(t), `SELECT count(*) FROM cowork_blob_pieces`))
}

// pooled connects to the test database without emptying it.
func pooled(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
}

// TestCoworkUpload_OnePartIsSentOnceAtATime sends one part from several
// sides at once again and again, and finishes from two.
func TestCoworkUpload_OnePartIsSentOnceAtATime(t *testing.T) {
	ctx := context.Background()
	held := &watchedStore{Store: memory.New()}
	w := newUploadWorld(t, "uploadtwice", filesIn(held))
	underWay, most, busy := atomic.Int64{}, atomic.Int64{}, atomic.Int64{}
	held.put = func(_ string, _ []byte, put func() error) error {
		now := underWay.Add(1)
		defer underWay.Add(-1)
		for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
		}
		time.Sleep(time.Millisecond)
		return put()
	}
	for range 25 {
		data := randomBytes(64)
		u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "a.bin", Size: 64})
		require.NoError(t, err)
		var sends sync.WaitGroup
		for range 4 {
			sends.Go(func() {
				err := w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, data)
				var retry *document.RetryError
				switch {
				case errors.As(err, &retry):
					assert.True(t, errorx.IsKind(err, errorx.KindAborted), "%v", err)
					busy.Add(1)
				case err != nil:
					t.Errorf("a part: %v", err)
				}
			})
		}
		sends.Wait()
		pages := make([]document.Node, 2)
		for i := range pages {
			sends.Go(func() {
				var err error
				pages[i], err = w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
				assert.NoError(t, err)
			})
		}
		sends.Wait()
		assert.Equal(t, pages[0].ID, pages[1].ID)
		assert.Equal(t, data, fileBytes(t, w.store, w.org, pages[0].ID))
	}
	assert.EqualValues(t, 1, most.Load(), "no two sends of a part store it at once")
	assert.Positive(t, busy.Load())
	assert.Len(t, objects(t, held), 25, "and no object is left beside the kept one")
	assert.Equal(t, 25, countRows(t, w.pool, `SELECT count(*) FROM cowork_nodes WHERE kind = 'file'`))
}

// TestCoworkUpload_AReplacementTakesTheNameOnlyWhereTheTitleWasOne
// replaces files over versions, by an upload and in one request.
func TestCoworkUpload_AReplacementTakesTheNameOnlyWhereTheTitleWasOne(t *testing.T) {
	ctx := context.Background()
	held := memory.New()
	w := newUploadWorld(t, "uploadreplace", filesIn(held))
	n := uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "a.csv"}, []byte("a,b\n"))
	assert.Equal(t, "text/csv", n.File.MediaType)
	first := n.File.ID
	n = uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "b.md", Page: n.ID, Version: n.Version}, []byte("# b\n"))
	assert.Equal(t, "b.md", n.Title, "the title was the old file's name")
	assert.Equal(t, 2, n.Version)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND version = 1 AND file_id = $2`, n.ID, first),
		"the version before keeps the file it had")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND version = 2 AND file_id = $2`, n.ID, n.File.ID))
	title := "Minutes"
	n, err := w.store.ChangeNode(ctx, w.org, w.ada, n.ID, document.NodeChange{Title: &title, Version: n.Version})
	require.NoError(t, err)
	stale := document.UploadDraft{Name: "c.txt", Page: n.ID, Version: n.Version, Size: 0}
	u, err := w.store.StartUpload(ctx, w.org, w.ada, stale)
	require.NoError(t, err)
	n = uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "c.txt", Page: n.ID, Version: n.Version}, []byte("c"))
	assert.Equal(t, "Minutes", n.Title, "any other title stays")
	assert.Equal(t, "c.txt", n.File.Name)
	_, err = w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
	assert.ErrorIs(t, err, document.ErrConflict, "a file is written over the version it names")
	_, err = w.store.StartUpload(ctx, w.org, w.ada, stale)
	assert.ErrorIs(t, err, document.ErrConflict)
	require.NoError(t, w.store.CancelUpload(ctx, w.org, w.ada, u.ID))

	u, err = w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "c2.txt", Page: n.ID, Version: n.Version})
	require.NoError(t, err)
	renamed := "Notes"
	n, err = w.store.ChangeNode(ctx, w.org, w.ada, n.ID, document.NodeChange{Title: &renamed, Version: n.Version})
	require.NoError(t, err)
	over, err := w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
	require.NoError(t, err, "the page moved on and its file did not")
	assert.Equal(t, n.Version+1, over.Version)
	assert.Equal(t, "Notes", over.Title)
	assert.Equal(t, "c2.txt", over.File.Name)
	title = "Minutes"
	n, err = w.store.ChangeNode(ctx, w.org, w.ada, n.ID, document.NodeChange{Title: &title, Version: over.Version})
	require.NoError(t, err)

	n, err = w.store.PutFile(ctx, w.org, w.ada, n.ID, n.Version, []byte("whole"))
	require.NoError(t, err)
	assert.Empty(t, n.File.Name, "a file of one request has no name")
	n = uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "d.txt", Page: n.ID, Version: n.Version}, nil)
	assert.Equal(t, "Minutes", n.Title, "and replacing it leaves the title")
	assert.Empty(t, fileBytes(t, w.store, w.org, n.ID), "an empty file has no part")
	_, err = w.store.PutFile(ctx, w.org, w.ada, n.ID, 0, make([]byte, document.MaxFileBytes+1))
	var large *document.FileSizeError
	require.ErrorAs(t, err, &large)
	assert.EqualValues(t, document.MaxFileBytes, large.Limit)
	assert.Zero(t, w.usage(t).Reserved)
}

// TestCoworkUpload_ANewPageWaitsForItsParent finishes under a page
// that went to the trash, then under one that is gone: both refuse, and
// what was sent stays until the upload lapses.
func TestCoworkUpload_ANewPageWaitsForItsParent(t *testing.T) {
	ctx := context.Background()
	held := &watchedStore{Store: memory.New()}
	w := newUploadWorld(t, "uploadparent", filesIn(held))
	for name, c := range map[string]struct {
		purged bool
		want   error
	}{"in the trash": {false, document.ErrTrashed}, "gone": {true, document.ErrUnknownParent}} {
		parent, err := w.store.CreateNode(ctx, w.org, w.ada, document.NodeDraft{Title: "Papers", Kind: document.NodePage})
		require.NoError(t, err, name)
		u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "a.bin", Parent: parent.ID, Size: 3})
		require.NoError(t, err, name)
		require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, []byte("abc")), name)
		_, err = w.store.TrashNode(ctx, w.org, w.ada, parent.ID, nil)
		require.NoError(t, err, name)
		if c.purged {
			require.NoError(t, w.store.PurgeNode(ctx, w.org, w.ada, parent.ID, true, nil), name)
		}
		_, err = w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
		assert.ErrorIs(t, err, c.want, name)
		kept, err := w.store.Upload(ctx, w.org, w.ada, u.ID)
		require.NoError(t, err, name)
		assert.Equal(t, []int{0}, kept.Parts, name)
	}
}

// TestCoworkUpload_AFileOfTheDatabaseGivesWayToOneOfTheStore replaces a
// file kept before there was a store, which is read until then.
func TestCoworkUpload_AFileOfTheDatabaseGivesWayToOneOfTheStore(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "uploadolder")
	ada := w.owner.String()
	cold := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	assert.Equal(t, secret+" bytes", string(fileBytes(t, cold, w.org, w.file)), "it needs no store")
	_, err := cold.File(ctx, w.org, w.sent, "", 0)
	assert.ErrorIs(t, err, document.ErrFilesUnavailable, "a file of a store this process has none of is not missing")
	_, err = cold.StartUpload(ctx, w.org, ada, document.UploadDraft{Name: "a", Size: 1})
	assert.ErrorIs(t, err, document.ErrFilesUnconfigured)
	_, err = cold.PutFile(ctx, w.org, ada, w.file, 0, []byte("x"))
	assert.ErrorIs(t, err, document.ErrFilesUnconfigured)

	n, err := w.store.PutFile(ctx, w.org, ada, w.file, 1, []byte("newer"))
	require.NoError(t, err)
	assert.Equal(t, "newer", string(fileBytes(t, w.store, w.org, w.file)))
	assert.Equal(t, 2, n.Version)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM cowork_files WHERE node_id = $1`, w.file))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM cowork_node_versions WHERE node_id = $1 AND version = 1 AND file_id IS NULL`, w.file),
		"a version from before says nothing of its file")
}

// TestCoworkUpload_APageWithNoFileTakesOneThroughANewTitle finishes over
// a file page nothing was put in, whose title changed meanwhile.
func TestCoworkUpload_APageWithNoFileTakesOneThroughANewTitle(t *testing.T) {
	ctx := context.Background()
	w := newUploadWorld(t, "uploadnofile", filesIn(memory.New()))
	n, err := w.store.CreateNode(ctx, w.org, w.ada, document.NodeDraft{Title: "Empty", Kind: document.NodeFile})
	require.NoError(t, err)
	require.Nil(t, n.File)
	u, err := w.store.StartUpload(ctx, w.org, w.ada, document.UploadDraft{Name: "a.txt", Page: n.ID, Version: n.Version, Size: 1})
	require.NoError(t, err)
	require.NoError(t, w.store.PutUploadPart(ctx, w.org, w.ada, u.ID, 0, []byte("a")))
	title := "Still empty"
	n, err = w.store.ChangeNode(ctx, w.org, w.ada, n.ID, document.NodeChange{Title: &title, Version: n.Version})
	require.NoError(t, err)
	over, err := w.store.FinishUpload(ctx, w.org, w.ada, u.ID)
	require.NoError(t, err)
	assert.Equal(t, n.Version+1, over.Version)
	assert.Equal(t, "a", string(fileBytes(t, w.store, w.org, over.ID)))
}

// TestCoworkUpload_NothingGoesOverAFileOfTheDatabaseThatMoved refuses an
// upload over a page whose version moved while the database keeps its
// file, since no version says which file that was.
func TestCoworkUpload_NothingGoesOverAFileOfTheDatabaseThatMoved(t *testing.T) {
	ctx := context.Background()
	w := newSealedWorld(t, "uploaddbmoved")
	ada := w.owner.String()
	u, err := w.store.StartUpload(ctx, w.org, ada, document.UploadDraft{Name: "a.bin", Page: w.file, Version: 1})
	require.NoError(t, err)
	title := "Renamed"
	_, err = w.store.ChangeNode(ctx, w.org, ada, w.file, document.NodeChange{Title: &title, Version: 1})
	require.NoError(t, err)
	_, err = w.store.FinishUpload(ctx, w.org, ada, u.ID)
	assert.ErrorIs(t, err, document.ErrConflict)
	assert.Equal(t, secret+" bytes", string(fileBytes(t, w.store, w.org, w.file)))
}

// TestCoworkUpload_SomebodyHasSoManyOpenAtOnce holds the twenty, which
// another person's are not counted into and a lapsed one is not.
func TestCoworkUpload_SomebodyHasSoManyOpenAtOnce(t *testing.T) {
	ctx := context.Background()
	w := newUploadWorld(t, "uploadmany", filesIn(memory.New()))
	d := document.UploadDraft{Name: "a.bin", Size: 1}
	for range document.MaxUploads {
		_, err := w.store.StartUpload(ctx, w.org, w.ada, d)
		require.NoError(t, err)
	}
	_, err := w.store.StartUpload(ctx, w.org, w.ada, d)
	assert.ErrorIs(t, err, document.ErrUploads)
	_, err = w.store.StartUpload(ctx, w.org, w.sender.String(), d)
	require.NoError(t, err)
	w.later(t, 25*time.Hour)
	_, err = w.store.StartUpload(ctx, w.org, w.ada, d)
	require.NoError(t, err)
	assert.EqualValues(t, document.MaxUploads+2, w.usage(t).Reserved, "a lapsed one holds its room until it is cleared")
	w.clear(t)
	assert.EqualValues(t, 1, w.usage(t).Reserved)
}

// TestCoworkUpload_APieceThatDoesNotOpenEndsTheAnswer breaks one object
// of a file.
func TestCoworkUpload_APieceThatDoesNotOpenEndsTheAnswer(t *testing.T) {
	ctx := context.Background()
	held := memory.New()
	w := newUploadWorld(t, "uploadbroken", filesIn(held))
	n := uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "a.bin"}, randomBytes(pieceSize+1))
	var second string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT object_id::text FROM cowork_blob_pieces WHERE number = 1`).Scan(&second))
	require.NoError(t, held.Put(ctx, second, randomBytes(40)))
	f, err := w.store.File(ctx, w.org, n.ID, "", 0)
	require.NoError(t, err)
	read, ended := 0, error(nil)
	for data, err := range f.Read(ctx, 0, f.Size-1) {
		read, ended = read+len(data), err
	}
	assert.Equal(t, pieceSize, read)
	assert.ErrorIs(t, ended, cowork.ErrPieceDamaged)
}

// TestMigration000194_GoesBackOnlyWhileTheStoreHoldsNothing takes the
// migration back over a file, which it refuses, and without one.
func TestMigration000194_GoesBackOnlyWhileTheStoreHoldsNothing(t *testing.T) {
	ctx := context.Background()
	w := newUploadWorld(t, "mig189", filesIn(memory.New()))
	// What stands on a column of its goes first, as it does on the way back.
	messages, err := os.ReadFile(downOf(t, "direct_messages"))
	require.NoError(t, err)
	errands, err := os.ReadFile(downOf(t, "task_errands"))
	require.NoError(t, err)
	rises, err := os.ReadFile(downOf(t, "outside_words_of_before"))
	require.NoError(t, err)
	marks, err := os.ReadFile(downOf(t, "outside_words"))
	require.NoError(t, err)
	down, err := os.ReadFile(downOf(t, "cowork_uploads"))
	require.NoError(t, err)
	n := uploadFile(t, w.store, w.org, w.ada, document.UploadDraft{Name: "a.bin"}, []byte("a"))
	back := func() error {
		tx, err := w.pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		_, err = tx.Exec(ctx, string(messages))
		require.NoError(t, err)
		_, err = tx.Exec(ctx, string(errands))
		require.NoError(t, err)
		_, err = tx.Exec(ctx, string(rises))
		require.NoError(t, err)
		_, err = tx.Exec(ctx, string(marks))
		require.NoError(t, err)
		_, err = tx.Exec(ctx, string(down))
		return err
	}
	assert.ErrorContains(t, back(), "1 cowork files are in the store")
	_, err = w.store.TrashNode(ctx, w.org, w.ada, n.ID, nil)
	require.NoError(t, err)
	require.NoError(t, w.store.PurgeNode(ctx, w.org, w.ada, n.ID, true, nil))
	assert.ErrorContains(t, back(), "1 objects are to be deleted")
	w.later(t, 8*24*time.Hour)
	w.clear(t)
	assert.NoError(t, back())
}
