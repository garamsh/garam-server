package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/cowork"
)

// reserved answers the pages at the top that garam keeps, by name, and
// the other top pages' ids.
func (h *coworkHTTP) reserved(ctx context.Context) (map[document.Reserved]document.Node, []document.Node) {
	h.t.Helper()
	top, err := h.store.AllChildren(ctx, h.acme, "")
	require.NoError(h.t, err)
	kept, others := map[document.Reserved]document.Node{}, []document.Node{}
	for _, p := range top {
		if p.Reserved == "" {
			others = append(others, p)
		} else {
			kept[p.Reserved] = p
		}
	}
	return kept, others
}

// skill makes a skill as ada and answers the ID of its page.
func (h *coworkHTTP) skill(title string) string {
	h.t.Helper()
	status, _, out := h.do("ada", http.MethodPost, "/v1/orgs/acme/skills", map[string]any{"title": title})
	require.Equal(h.t, http.StatusCreated, status, out)
	assert.Equal(h.t, title, out["name"])
	assert.Equal(h.t, false, out["on"])
	assert.NotContains(h.t, out, "version")
	return out["id"].(string)
}

func TestCoworkSkills_TheFirstMakesTheSkillsPageAtTheEndOfTheTop(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	before := h.page("Plans", "page")["id"]
	kept, _ := h.reserved(ctx)
	require.NotContains(t, kept, document.ReservedSkills, "no organization holds one before its first skill")

	first, second := h.skill("Refunds"), h.skill("Returns")

	kept, others := h.reserved(ctx)
	under := kept[document.ReservedSkills]
	assert.Equal(t, document.SkillsTitle, under.Title)
	require.Len(t, others, 1)
	assert.Equal(t, before, others[0].ID)
	assert.Greater(t, under.Position, others[0].Position, "after the pages there were")
	children, err := h.store.AllChildren(ctx, h.acme, under.ID)
	require.NoError(t, err)
	require.Len(t, children, 2)
	assert.ElementsMatch(t, []string{first, second}, []string{children[0].ID, children[1].ID})

	for _, title := range []string{" ", strings.Repeat("t", 101)} {
		status, _, out := h.do("ada", http.MethodPost, "/v1/orgs/acme/skills", map[string]any{"title": title})
		assert.Equal(t, http.StatusBadRequest, status, out)
	}
	status, _, out := h.do("eve", http.MethodPost, "/v1/orgs/acme/skills", map[string]any{"title": "Theirs"})
	assert.Equal(t, http.StatusForbidden, status, out)
}

func TestCoworkSkills_TwoFirstSkillsAtOnceShareOneSkillsPage(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	var group sync.WaitGroup
	for _, title := range []string{"One", "Two", "Three", "Four"} {
		group.Go(func() {
			_, err := h.store.CreateSkill(ctx, h.acme, "ada", title)
			assert.NoError(t, err)
		})
	}
	group.Wait()

	kept, others := h.reserved(ctx)
	assert.Empty(t, others)
	children, err := h.store.AllChildren(ctx, h.acme, kept[document.ReservedSkills].ID)
	require.NoError(t, err)
	assert.Len(t, children, 4)
}

// A member files pages under the skills' page, and nothing else is done
// to the page itself.
func TestCoworkSkills_TheSkillsPageTakesPagesAndStaysAsItIs(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	ada := "grn:root/iam/user/ada"
	h.skill("Refunds")
	kept, _ := h.reserved(ctx)
	under := kept[document.ReservedSkills]

	made, err := h.store.CreateNode(ctx, h.acme, ada, document.NodeDraft{Parent: under.ID, Title: "By hand"})
	require.NoError(t, err)
	elsewhere := h.page("Drafts", "page")["id"].(string)
	_, err = h.store.MoveNode(ctx, h.acme, ada, elsewhere, document.NodeMove{Parent: under.ID, After: made.ID})
	require.NoError(t, err)
	listed, err := h.store.Children(ctx, h.acme, under.ID, document.Without{}, document.Cursor{}, document.ChildrenPerPage)
	require.NoError(t, err)
	assert.Len(t, listed, 3)

	require.NoError(t, h.store.Pin(ctx, h.acme, under.ID, true))
	pinned, err := h.store.Pins(ctx, h.acme)
	require.NoError(t, err)
	require.Len(t, pinned, 1)
	assert.Equal(t, under.ID, pinned[0].ID)
	_, err = h.store.SetShares(ctx, h.acme, ada, under.ID,
		[]document.ShareDraft{{Recipient: "grn:root/iam/user/bob", Role: document.RoleView}}, nil)
	assert.NoError(t, err, "and is shared")

	for _, kind := range []document.NodeKind{document.NodeCanvas, document.NodeFile, document.NodeChatRoom} {
		_, err := h.store.CreateNode(ctx, h.acme, ada, document.NodeDraft{Parent: under.ID, Title: "Other", Kind: kind})
		assert.ErrorIs(t, err, document.ErrReserved, kind)
	}
	canvas := h.page("Board", "canvas")["id"].(string)
	_, err = h.store.MoveNode(ctx, h.acme, ada, canvas, document.NodeMove{Parent: under.ID})
	assert.ErrorIs(t, err, document.ErrReserved, "a canvas is not moved under it")

	title := "Mine"
	for name, call := range map[string]func() error{
		"its name": func() error {
			_, err := h.store.ChangeNode(ctx, h.acme, ada, under.ID, document.NodeChange{Title: &title, Version: under.Version})
			return err
		},
		"its values": func() error {
			_, err := h.store.SetProperties(ctx, h.acme, ada, under.ID, 0, map[string]json.RawMessage{})
			return err
		},
		"its sheet": func() error {
			_, err := h.store.ChangeSheet(ctx, h.acme, ada, under.ID, cowork.Sheet{}, under.Version, nil)
			return err
		},
		"editing it together": func() error {
			_, err := h.store.JoinLive(ctx, h.acme, under.ID)
			return err
		},
		"moving it": func() error {
			_, err := h.store.MoveNode(ctx, h.acme, ada, under.ID, document.NodeMove{Parent: made.ID})
			return err
		},
		"the trash": func() error {
			_, err := h.store.TrashNode(ctx, h.acme, ada, under.ID, nil)
			return err
		},
		"a file of it": func() error {
			_, err := h.store.StartUpload(ctx, h.acme, ada, document.UploadDraft{Name: "a.txt", Size: 1, Parent: under.ID})
			return err
		},
	} {
		assert.ErrorIs(t, call(), document.ErrReserved, name)
	}
}

// The skills' page is no result of a read over the pages; what is under
// it is.
func TestCoworkSkills_TheSkillsPageIsNotAmongThePagesRead(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	id := h.skill("Refunds")

	read, err := h.store.Scan(ctx, h.acme, document.Cursor{}, 100)
	require.NoError(t, err)
	ids := make([]string, len(read))
	for i, p := range read {
		ids[i] = p.ID
	}
	assert.Equal(t, []string{id}, ids)
}

// orgSkillsMigration is the migration that reserves the skills' page.
const orgSkillsMigration = 228

// Going down keeps the skills' page and what is under it as ordinary
// pages, sealed as they were, and the next skill after going up again
// makes a skills' page of its own.
func TestMigrationOrgSkillsPage_GoesDownKeepingWhatWasWritten(t *testing.T) {
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), "migrate_org_skills")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	// Written by this release's store, on its schema.
	require.NoError(t, m.Up())
	p := connect(t, databaseURL, nil)
	org := orgRootGRN("acme")
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'acme', now(), now())`, org.String())
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	made, err := store.CreateSkill(ctx, org, "ada", "Refunds")
	require.NoError(t, err)
	under, err := store.SkillsPage(ctx, org)
	require.NoError(t, err)

	require.NoError(t, m.Migrate(orgSkillsMigration))
	require.NoError(t, m.Steps(-1), "down")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE reserved = 'skills'`))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE id = ANY($1::uuid[]) AND title_sealed IS NOT NULL`, []string{under, made.ID}))

	require.NoError(t, m.Steps(1), "and up again")
	require.NoError(t, m.Up())
	for id, title := range map[string]string{under: document.SkillsTitle, made.ID: "Refunds"} {
		page, err := store.Node(ctx, org, id)
		require.NoError(t, err)
		assert.Equal(t, title, page.Title)
		assert.Empty(t, page.Reserved)
	}
	_, err = store.CreateSkill(ctx, org, "ada", "Returns")
	require.NoError(t, err)
	again, err := store.SkillsPage(ctx, org)
	require.NoError(t, err)
	assert.NotEqual(t, under, again)
}
