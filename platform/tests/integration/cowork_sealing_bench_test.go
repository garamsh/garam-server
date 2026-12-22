package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/cowork"
)

// The organization the reads are measured in: a page over each
// thousand, each page with values of three properties and two kilobytes
// of text.
const (
	benchParents = 5
	benchPages   = 1000
)

// BenchmarkCoworkReads measures what a person waits on in an
// organization of five thousand pages, sealed and in plaintext, and how
// long one pass takes to seal the pages and their versions:
//
//	go test -run '^$' -bench CoworkReads -benchtime 0.3s \
//	  ./tests/integration
func BenchmarkCoworkReads(b *testing.B) {
	ctx := context.Background()
	w := newRegistrationWorld(b, "sealbench")
	store := documentpg.New(w.pool, yjsEngine(b), spaceKeys(b))
	ada := w.owner.String()
	body := strings.Repeat("Check the registry before the copy. ", 57)
	var parent, one string
	for i := range benchParents {
		page, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: fmt.Sprintf("Project %d", i)})
		require.NoError(b, err)
		sheet := cowork.NewSheet()
		sheet.Properties = []cowork.Definition{{ID: "area", Name: "Area", Kind: cowork.KindText}}
		_, err = store.ChangeSheet(ctx, w.org, ada, page.ID, sheet, page.Version, nil)
		require.NoError(b, err)
		parent = page.ID
		for j := range benchPages {
			child, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
				Parent: parent, Title: fmt.Sprintf("Task %d of project %d", j, i), Body: &body,
				Properties: document.Properties{
					"area": json.RawMessage(`"operations"`), "status": json.RawMessage(`"doing"`),
					"assignee": value(b, cowork.Person(ada)),
				},
			})
			require.NoError(b, err)
			one = child.ID
		}
	}
	everyone := func(_ context.Context, pages []document.Node) ([]document.Node, error) { return pages, nil }
	find := func(b *testing.B, s *documentpg.Store, keep func(document.Node) bool, max int) int {
		got, err := document.Find(ctx, s, w.org, everyone, keep, max)
		require.NoError(b, err)
		return len(got)
	}
	reads := []struct {
		name string
		read func(b *testing.B, store *documentpg.Store) int
		want int
	}{
		{"a page", func(b *testing.B, s *documentpg.Store) int {
			_, err := s.Node(ctx, w.org, one)
			require.NoError(b, err)
			return 1
		}, 1},
		{"a list of 100", func(b *testing.B, s *documentpg.Store) int {
			got, err := s.Children(ctx, w.org, parent, document.Without{}, document.Cursor{}, document.ChildrenPerPage)
			require.NoError(b, err)
			return len(got)
		}, document.ChildrenPerPage},
		{"a view over 1000", func(b *testing.B, s *documentpg.Store) int {
			got, err := s.AllChildren(ctx, w.org, parent)
			require.NoError(b, err)
			return len(got)
		}, benchPages},
		{"the tree", func(b *testing.B, s *documentpg.Store) int {
			got, err := s.Tree(ctx, w.org, document.Without{})
			require.NoError(b, err)
			return len(got)
		}, document.TreeNodes},
		{"a search that reads all 5000", func(b *testing.B, s *documentpg.Store) int {
			return find(b, s, func(n document.Node) bool { return document.Matches(n, "nowhere") }, 50)
		}, 0},
		{"an agenda over 5000", func(b *testing.B, s *documentpg.Store) int {
			return find(b, s, func(n document.Node) bool { return document.Names(n, ada) }, document.MaxScan)
		}, benchParents * benchPages},
	}
	measure := func(state string) {
		for _, r := range reads {
			b.Run(state+"/"+r.name, func(b *testing.B) {
				for b.Loop() {
					require.Equal(b, r.want, r.read(b, store))
				}
			})
		}
	}
	// Taken in turns, so what else the machine does falls on both.
	compact := func() {
		_, err := w.pool.Exec(ctx, `VACUUM FULL ANALYZE cowork_nodes`)
		require.NoError(b, err)
	}
	for range 3 {
		compact()
		measure("sealed")
		require.NoError(b, store.Unseal(ctx))
		compact()
		measure("plaintext")
		b.Run("sealing the plaintext rows", func(b *testing.B) {
			for range b.N {
				require.NoError(b, store.Seal(ctx))
			}
		})
	}
}
