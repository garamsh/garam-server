package orgexport_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// oneRow is a Repository of one export, which waits to be made.
type oneRow struct {
	orgexport.Repository
	mu       sync.Mutex
	try      orgexport.Try
	taken    bool
	objects  []string
	renewing error
	// ended is told how the try ended, once.
	ended chan string
	size  int64
}

func newOneRow() *oneRow {
	return &oneRow{ended: make(chan string, 1), try: orgexport.Try{
		ID: id, Org: grn.Org("seum"), Holder: "holder", Number: 1, Key: blob.NewUnsizedKey(),
	}}
}

func (r *oneRow) Take(context.Context, time.Duration) (orgexport.Try, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	first := !r.taken
	r.taken = true
	return r.try, first, nil
}

func (r *oneRow) Renew(context.Context, orgexport.Try, time.Duration) error { return r.renewing }
func (r *oneRow) Held(context.Context, orgexport.Try) error                 { return nil }
func (r *oneRow) Lapse(context.Context, time.Duration, time.Duration) error { return nil }
func (r *oneRow) DueObjects(context.Context, string, int) ([]string, error) { return nil, nil }

func (r *oneRow) NamePiece(_ context.Context, _ orgexport.Try, number int, _ time.Duration) (string, error) {
	r.objects = append(r.objects, fmt.Sprintf("object-%06d", number))
	return r.objects[number], nil
}

func (r *oneRow) Finish(_ context.Context, _ orgexport.Try, size int64, _, _ int, _ []orgexport.Item) error {
	r.size = size
	r.ended <- "ready"
	return nil
}

func (r *oneRow) GiveBack(_ context.Context, _ orgexport.Try, failed bool) error {
	r.ended <- map[bool]string{true: "failed once", false: "given back"}[failed]
	return nil
}

func (r *oneRow) Abandon(context.Context, orgexport.Try) error {
	r.ended <- "failed"
	return nil
}

// file is what the pieces in store hold together.
func (r *oneRow) file(t *testing.T, store blob.Store) []byte {
	t.Helper()
	f := orgexport.File{ID: r.try.ID, Try: r.try.Number, Key: r.try.Key, Objects: r.objects}
	var whole []byte
	for i, object := range r.objects {
		sealed, err := store.Get(context.Background(), object)
		require.NoError(t, err)
		plain, err := f.Piece(i).Open(f.Key, sealed)
		require.NoError(t, err)
		whole = append(whole, plain...)
	}
	return whole
}

type partFunc func(ctx context.Context, w orgexport.Writer) error

func (f partFunc) WriteExport(ctx context.Context, _ grn.GRN, w orgexport.Writer) error {
	return f(ctx, w)
}

// makeOne runs a service until it has made the export of rows.
func makeOne(rows *oneRow, store blob.Store, limit int64, part partFunc) string {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		orgexport.NewService(rows, store, []orgexport.Part{part}, orgexport.Room{File: limit}, orgexport.DefaultPace).Run(ctx)
	}()
	how := <-rows.ended
	cancel()
	<-done
	return how
}

// entry is one file of a ZIP, as a program finds it.
type entry struct {
	Name, Text string
	Method     uint16
	Modified   time.Time
}

func entriesOf(t *testing.T, whole []byte) []entry {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(whole), int64(len(whole)))
	require.NoError(t, err)
	var out []entry
	for _, f := range z.File {
		r, err := f.Open()
		require.NoError(t, err)
		text, err := io.ReadAll(r)
		require.NoError(t, err)
		out = append(out, entry{f.Name, string(text), f.Method, f.Modified.UTC()})
	}
	return out
}

// keptForm is a file as version 1 is made. Programs outside garam read
// that form. A change of it raises [orgexport.FormatVersion] and keeps a
// file of the new version beside this one.
const keptForm = "testdata/version-1.zip"

func TestService_TheFormOfTheFileIsTheOneThatIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows, store := newOneRow(), memory.New()
		how := makeOne(rows, store, 1<<30, func(_ context.Context, w orgexport.Writer) error {
			if err := orgexport.WriteObject(w, "organization/organization.json", map[string]string{"name": "Seum <세움>"}); err != nil {
				return err
			}
			list, err := orgexport.NewList(w, "organization/members.json")
			if err != nil {
				return err
			}
			for _, name := range []string{"Ada", "Bob"} {
				if err := list.Add(map[string]string{"name": name}); err != nil {
					return err
				}
			}
			if err := list.Close(); err != nil {
				return err
			}
			if list, err = orgexport.NewList(w, "organization/teams.json"); err != nil {
				return err
			}
			if err := list.Close(); err != nil {
				return err
			}
			to, err := w.Create("documents/"+orgexport.FileName("사진.png", id), true)
			if err != nil {
				return err
			}
			if _, err := to.Write([]byte("a picture")); err != nil {
				return err
			}
			if to, err = w.Create("records/changes.jsonl", false); err != nil {
				return err
			}
			for _, what := range []string{"a", "b"} {
				if err := orgexport.WriteLine(to, map[string]string{"what": what}); err != nil {
					return err
				}
			}
			w.Pass(orgexport.Item{Kind: "page", ID: id})
			return nil
		})
		require.Equal(t, "ready", how)
		whole := rows.file(t, store)
		assert.EqualValues(t, len(whole), rows.size)
		if os.Getenv("GARAM_KEEP_FORM") != "" {
			require.NoError(t, os.WriteFile(keptForm, whole, 0o644))
		}
		kept, err := os.ReadFile(keptForm)
		require.NoError(t, err)
		assert.Equal(t, entriesOf(t, kept), entriesOf(t, whole))
	})
}

// sink keeps the names of objects and none of their bytes.
type sink struct {
	blob.Store
	// every is how many objects come between two looks at the memory.
	every int
	most  uint64
	puts  int
}

func (s *sink) Put(_ context.Context, _ string, _ []byte) error {
	if s.puts++; s.puts%s.every == 0 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		s.most = max(s.most, m.HeapAlloc)
	}
	return nil
}

func TestService_TenGibibytesTakeNoMoreMemoryThanAFewPieces(t *testing.T) {
	const size, large = 10 << 30, 5 << 30
	rows, store := newOneRow(), &sink{every: 64}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	how := makeOne(rows, store, 11<<30, func(_ context.Context, w orgexport.Writer) error {
		chunk := make([]byte, blob.UnsizedPieceSize)
		// The first is past 4 GiB, which only a ZIP64 holds.
		for i, n := 0, 0; n < size; i++ {
			to, err := w.Create(fmt.Sprintf("documents/%d", i), true)
			if err != nil {
				return err
			}
			want := 64 << 20
			if i == 0 {
				want = large
			}
			for wrote := 0; wrote < want; wrote += len(chunk) {
				if _, err := to.Write(chunk); err != nil {
					return err
				}
			}
			n += want
		}
		return nil
	})
	require.Equal(t, "ready", how)
	assert.Greater(t, rows.size, int64(size))
	require.Greater(t, store.puts, 2*64)
	assert.Less(t, int64(store.most)-int64(before.HeapAlloc), int64(8*blob.UnsizedPieceSize))
}

// smallFiles writes count files, each with a name of length bytes in the
// deepest folder.
func smallFiles(count, length int) partFunc {
	return func(_ context.Context, w orgexport.Writer) error {
		folder := "documents/" + strings.Repeat(strings.Repeat("a", 24)+"/", 8)
		for i := range count {
			name := fmt.Sprintf("%s%0*d", folder, length-len(folder), i)
			if err := orgexport.WriteObject(w, name, i); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestService_AHundredThousandSmallFilesInDeepFoldersTakeALittleMemory(t *testing.T) {
	rows, store := newOneRow(), &sink{every: 1}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	how := makeOne(rows, store, 1<<30, smallFiles(100_000, 320))
	require.Equal(t, "ready", how)
	// 32 MB of names, and what the ZIP and its list say of each file.
	assert.Less(t, int64(store.most)-int64(before.HeapAlloc), int64(96<<20))
}

func TestService_MoreFilesOrLongerNamesThanItKeepsInMindFailForGood(t *testing.T) {
	for name, part := range map[string]partFunc{
		"files": smallFiles(100_001, 240),
		"names": smallFiles(60_000, 600),
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, "failed", makeOne(newOneRow(), &sink{every: 1 << 30}, 1<<30, part))
		})
	}
}

func TestService_AFilePastTheLimitFailsForGood(t *testing.T) {
	for limit, want := range map[int64]string{blob.UnsizedPieceSize: "failed", 3 * blob.UnsizedPieceSize: "ready"} {
		how := makeOne(newOneRow(), memory.New(), limit, func(_ context.Context, w orgexport.Writer) error {
			to, err := w.Create("documents/large", true)
			if err != nil {
				return err
			}
			_, err = to.Write(make([]byte, 2*blob.UnsizedPieceSize))
			return err
		})
		assert.Equal(t, want, how)
	}
}

func TestService_APartThatPanicsFailsTheTryAlone(t *testing.T) {
	how := makeOne(newOneRow(), memory.New(), 1<<30, func(context.Context, orgexport.Writer) error {
		var none map[string]int
		none["a"]++
		return nil
	})
	assert.Equal(t, "failed once", how)
}

func TestService_WaitsAMinuteForAKeyAndNotForEver(t *testing.T) {
	for away, want := range map[time.Duration]string{time.Minute: "ready", time.Hour: "failed once"} {
		synctest.Test(t, func(t *testing.T) {
			back := time.Now().Add(away)
			reads := 0
			how := makeOne(newOneRow(), memory.New(), 1<<30, func(ctx context.Context, w orgexport.Writer) error {
				return w.Read(ctx, func(context.Context) error {
					if reads++; time.Now().Before(back) {
						return errorx.New(errorx.KindUnavailable, "the key service is away")
					}
					return nil
				})
			})
			assert.Equal(t, want, how)
			assert.Greater(t, reads, 1)
			assert.Less(t, reads, 60, "it is not asked without a pause")
		})
	}
}

func TestService_LeavesAFileItCannotHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows := newOneRow()
		rows.renewing = errorx.New(errorx.KindUnavailable, "the database is away")
		began := time.Now()
		var cause error
		var after time.Duration
		ctx, cancel := context.WithCancel(context.Background())
		part := partFunc(func(ctx context.Context, _ orgexport.Writer) error {
			<-ctx.Done()
			cause, after = context.Cause(ctx), time.Since(began)
			cancel()
			return cause
		})
		orgexport.NewService(rows, memory.New(), []orgexport.Part{part}, orgexport.Room{File: 1 << 30}, orgexport.DefaultPace).Run(ctx)
		assert.ErrorIs(t, cause, orgexport.ErrEnded, "another process may have it")
		assert.LessOrEqual(t, after, orgexport.DefaultPace.Lease+orgexport.DefaultPace.Lease/4)
		assert.Empty(t, rows.ended, "its row is not the process's to change")
	})
}
