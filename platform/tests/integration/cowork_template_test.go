package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/cowork"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// TestCoworkTemplate_MakingChangingAndDeletingOneAnnouncesNothing holds
// ADR-0436 decision 4 on the live feed, and decision 5: a person a body
// names is told of neither the save nor the start.
func TestCoworkTemplate_MakingChangingAndDeletingOneAnnouncesNothing(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "templates")
	ada, bob := l.w.owner.String(), l.w.sender
	heard, err := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil).Acquire(ctx)
	require.NoError(t, err)
	defer heard.Release()
	_, err = heard.Exec(ctx, "LISTEN "+documentpg.LiveChannel)
	require.NoError(t, err)
	announced := func() string {
		var all []string
		for {
			wait, cancel := context.WithTimeout(ctx, time.Second)
			n, err := heard.Conn().WaitForNotification(wait)
			cancel()
			if err != nil {
				return strings.Join(all, "\n")
			}
			all = append(all, n.Payload)
		}
	}
	told := func() int {
		out, err := l.store.Notices(ctx, document.NoticeQuery{Who: bob, Max: 10})
		require.NoError(t, err)
		return len(out)
	}
	mention := "[@Bob](person:" + bob.String() + ")\n"
	source, err := l.store.CreateNode(ctx, l.w.org, ada, document.NodeDraft{Title: "Source", Kind: document.NodePage, Body: &mention})
	require.NoError(t, err)
	require.Contains(t, announced(), pageNotice(source.ID), "an ordinary page is announced")
	require.Equal(t, 1, told(), "and tells whom it names")

	tpl, err := l.store.CreateNode(ctx, l.w.org, ada, document.NodeDraft{TemplateOf: source.ID})
	require.NoError(t, err)
	_, err = l.store.ChangeNode(ctx, l.w.org, ada, tpl.ID,
		document.NodeChange{Version: tpl.Version, Title: text("Renamed"), Body: text(mention + "more\n")})
	require.NoError(t, err)
	assert.NotContains(t, announced(), pageNotice(tpl.ID), "made and changed")
	assert.Equal(t, 1, told(), "saving and changing one tells nobody")

	_, err = l.store.CreateNode(ctx, l.w.org, ada, document.NodeDraft{FromTemplate: tpl.ID})
	require.NoError(t, err)
	assert.Equal(t, 1, told(), "starting from one tells nobody")

	// Values written onto a template make no task of it, plan no wake and
	// tell nobody, as they do on the page it was saved from.
	bot := l.bot(t)
	later := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	give := func(id string, patch map[string]json.RawMessage) document.Node {
		n, err := l.store.SetProperties(ctx, l.w.org, ada, id, 0, patch)
		require.NoError(t, err)
		return n
	}
	wakes := func(id string) int {
		return countRows(t, l.w.pool, `SELECT count(*) FROM cowork_wakes WHERE node_id = $1`, id)
	}
	meeting := map[string]json.RawMessage{"when": whenOf(t, later), "attendees": attendeesOf(t, bot.String())}
	task := map[string]json.RawMessage{"status": json.RawMessage(`"planned"`), "assignee": value(t, cowork.Person(bob.String()))}
	give(source.ID, meeting)
	require.Equal(t, 1, wakes(source.ID), "an ordinary meeting wakes its bot")
	give(tpl.ID, meeting)
	assert.Zero(t, wakes(tpl.ID))
	before := told()
	other := give(tpl.ID, task)
	assert.Equal(t, before, told(), "a template's values call on nobody")
	assert.NotContains(t, other.Properties, "requested_by", "nor make a task of it")

	announced()
	_, err = l.store.TrashNode(ctx, l.w.org, ada, tpl.ID, []string{tpl.ID})
	require.NoError(t, err)
	assert.NotContains(t, announced(), pageNotice(tpl.ID), "deleted")
}

// pageNotice is what a notice that the page id changed holds, the one a
// tree is redrawn by. The text's own revisions, which the streams of
// those who have the page open carry, do not hold it.
func pageNotice(id string) string { return `"page":"` + id + `"` }

// TestCoworkTemplate_AnUploadUnderOneIsRefusedAsItStarts keeps a file
// from being sent whole only to be refused.
func TestCoworkTemplate_AnUploadUnderOneIsRefusedAsItStarts(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "templateupload")
	l.store.WithFiles(filesIn(newFileStore(t)))
	ada := l.w.owner.String()
	source, err := l.store.CreateNode(ctx, l.w.org, ada, document.NodeDraft{Title: "Source", Kind: document.NodePage})
	require.NoError(t, err)
	tpl, err := l.store.CreateNode(ctx, l.w.org, ada, document.NodeDraft{TemplateOf: source.ID})
	require.NoError(t, err)

	_, err = l.store.StartUpload(ctx, l.w.org, ada, document.UploadDraft{Name: "a.txt", Size: 2, Parent: tpl.ID})

	assert.ErrorIs(t, err, cowork.ErrTemplate)
}
