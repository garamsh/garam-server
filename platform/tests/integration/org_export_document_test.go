package integration_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
)

// exportPages is an organization whose pages alone its file is made of.
type exportPages struct {
	exportWorld
	files blob.Store
	pages *documentpg.Store
	ada   string
}

func newExportPages(t *testing.T, name string) exportPages {
	t.Helper()
	w := exportPages{exportWorld: newExportWorld(t, name), files: memory.New()}
	w.pages, w.ada = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(w.files)), w.owner.String()
	return w
}

func (w exportPages) page(t *testing.T, parent, title string) document.Node {
	t.Helper()
	n, err := w.pages.CreateNode(context.Background(), w.org, w.ada, document.NodeDraft{Parent: parent, Title: title, Body: text(title + " says\n")})
	require.NoError(t, err)
	return n
}

// file is the organization's file, and the export it is of.
func (w exportPages) file(t *testing.T) (map[string]string, orgexport.Export) {
	t.Helper()
	store := memory.New()
	e := w.prepare(t)
	w.serve(t, store, w.pages)
	ready := w.becomes(t, e.ID, orgexport.Ready)
	return w.unpack(t, store, e.ID), ready
}

// leftOut is what the file says did not open.
func leftOut(t *testing.T, files map[string]string) []orgexport.Item {
	t.Helper()
	var m struct {
		LeftOut      int
		LeftOutItems []orgexport.Item
	}
	require.NoError(t, json.Unmarshal([]byte(files["manifest.json"]), &m))
	assert.Len(t, m.LeftOutItems, m.LeftOut)
	return m.LeftOutItems
}

// TestOrgExport_PagesStandInTheTreeTheyAreIn holds ADR-0479 decision 5: a
// page is in the folder of the one it is under, eight deep and no deeper,
// and what is in the trash is apart, under what went there with it.
func TestOrgExport_PagesStandInTheTreeTheyAreIn(t *testing.T) {
	w := newExportPages(t, "exporttree")
	ctx := context.Background()
	under := w.page(t, "", "deep")
	folders := []string{"documents"}
	for range 10 {
		folders = append(folders, "deep "+under.ID)
		under = w.page(t, under.ID, "deep")
	}
	away := w.page(t, "", "../away: con?")
	kept := w.page(t, away.ID, "kept")
	gone := w.page(t, away.ID, "gone")
	below := w.page(t, gone.ID, "below")
	_, err := w.pages.TrashNode(ctx, w.org, w.ada, gone.ID, nil)
	require.NoError(t, err)

	files, _ := w.file(t)
	assert.Equal(t, "# deep\n\ndeep says\n", files[strings.Join(folders[:9], "/")+"/deep "+under.ID+".md"], "the deepest page stands at the eighth folder")
	folder := "-away- con- " + away.ID
	assert.Contains(t, files, "documents/"+folder+".md")
	assert.Contains(t, files, "documents/"+folder+"/kept "+kept.ID+".md")
	assert.Contains(t, files, "trash/gone "+gone.ID+".md")
	assert.Contains(t, files, "trash/gone "+gone.ID+"/below "+below.ID+".md")
	assert.Empty(t, leftOut(t, files))
}

// TestOrgExport_AFileOfAPageIsWholeOrLeftOut sends a file of three pieces
// and damages another of as many at its end: the first is there byte for
// byte, and of the second no part is.
func TestOrgExport_AFileOfAPageIsWholeOrLeftOut(t *testing.T) {
	w := newExportPages(t, "exportfile")
	ctx := context.Background()
	whole, broken := randomBytes(2*pieceSize+5), randomBytes(2*pieceSize+5)
	sent := uploadFile(t, w.pages, w.org, w.ada, document.UploadDraft{Name: "whole.zip"}, whole)
	cut := uploadFile(t, w.pages, w.org, w.ada, document.UploadDraft{Name: "broken.zip"}, broken)
	var last string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT object_id FROM cowork_blob_pieces p JOIN cowork_blobs b ON b.id = p.blob_id
		WHERE b.page_id = $1 ORDER BY number DESC LIMIT 1`, cut.ID).Scan(&last))
	held, err := w.files.Get(ctx, last)
	require.NoError(t, err)
	held[len(held)-1] ^= 1
	require.NoError(t, w.files.Put(ctx, last, held))

	files, ready := w.file(t)
	assert.Equal(t, string(whole), files["documents/whole "+sent.ID+".zip"])
	assert.NotContains(t, files, "documents/broken "+cut.ID+".zip")
	assert.Contains(t, files["documents/broken.zip "+cut.ID+".page.json"], `"title": "broken.zip"`, "the page itself is there")
	assert.Equal(t, []orgexport.Item{{Kind: "file", ID: cut.ID}}, leftOut(t, files))
	assert.Equal(t, 1, ready.Passed)
}

// TestOrgExport_WhatDoesNotOpenKeepsNothingElseBack damages a page, a
// comment, a task's move and a skill's version. Each is named and left
// out, and what stands beside it is there.
func TestOrgExport_WhatDoesNotOpenKeepsNothingElseBack(t *testing.T) {
	w := newSealedWorld(t, "exportdamage")
	ctx := context.Background()
	e := exportPages{exportWorld: exportWorldOf(t, w.registrationWorld), pages: w.store}
	kept, err := w.store.Comment(ctx, onPage(w.org, w.page), w.sender.String(), document.CommentDraft{Body: "still here"}, document.CommentTelling{})
	require.NoError(t, err)
	flip := func(table, column, where string, args ...any) string {
		var id string
		require.NoError(t, w.pool.QueryRow(ctx, `UPDATE `+table+` SET `+column+` = set_byte(`+column+`, length(`+column+`) - 1,
			get_byte(`+column+`, length(`+column+`) - 1) # 1) WHERE `+where+` RETURNING coalesce(to_jsonb(`+table+`) ->> 'id', to_jsonb(`+table+`) ->> 'page_id')`,
			args...).Scan(&id))
		return id
	}
	page := flip("cowork_nodes", "body_sealed", "id = $1", w.page)
	comment := flip("cowork_comments", "body_sealed", "node_id = $1 AND id <> $2", w.page, kept.ID)
	flip("cowork_task_moves", "said", "id = (SELECT id FROM cowork_task_moves WHERE node_id = $1 ORDER BY seq LIMIT 1)", w.task)
	flip("cowork_questions", "said", "node_id = $1", w.task)
	skill := flip("org_skill_versions", "body", "org_grn = $1", w.org.String())

	files, _ := e.file(t)
	assert.ElementsMatch(t, []orgexport.Item{
		{Kind: "document", ID: page}, {Kind: "comment", ID: comment}, {Kind: "task", ID: w.task}, {Kind: "skill", ID: skill},
	}, leftOut(t, files))
	assert.Contains(t, files["documents/"+page+".comments.json"], "still here", "a page that does not open keeps no comment back")
	var beside int
	for name := range files {
		if strings.HasPrefix(name, "documents/"+secret+" page "+page+"/") {
			beside++
		}
	}
	assert.Positive(t, beside, "nor what is under it, which its title still names")
	assert.Contains(t, files["tasks/"+secret+" task "+w.task+".json"], secret+" move", "nor a move another")
}
