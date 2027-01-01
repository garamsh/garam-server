package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// noTasks is an organization moved to tasks that holds none.
type noTasks struct{ task.Repository }

func (noTasks) Open(context.Context, grn.GRN) error { return nil }

func (noTasks) Those(context.Context, grn.GRN, string, []string) ([]task.State, error) {
	return nil, nil
}

// oneService gives every page asked a preview, or fails as fail says,
// or waits as long as it is let.
type oneService struct {
	// The parts no preview reads.
	orgservice.Service
	fail error
	hang bool
	// marked is the page outside words are in.
	marked string
}

func (s oneService) Previews(ctx context.Context, _ grn.GRN, ids []string) (map[string]orgservice.Preview, error) {
	if s.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := map[string]orgservice.Preview{}
	for _, id := range ids {
		out[id] = orgservice.Preview{Title: "Menu", Kind: "page", Outside: id == s.marked}
	}
	return out, s.fail
}

func (oneService) Holds(context.Context, grn.GRN, rules.Origin) (bool, error) { return false, nil }

func (s oneService) CopyPreviews(ctx context.Context, _ string, ids []string) (map[string]orgservice.Preview, error) {
	return s.Previews(ctx, grn.GRN{}, ids)
}

// A delegated token reads a page's title only with the scope to read
// pages, and a service that fails or is slow costs its links their
// previews alone.
func TestLinkPreview_ATokenWithoutTheScopeAndAServiceThatDoesNotAnswer(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	d.f.server.WithTasks(noTasks{}).WithService(orgservice.Cowork, oneService{})
	page := "grn:" + d.f.slug + "/iam/document/" + uuid.NewString()
	state := func(t *testing.T, token string) apigen.LinkPreviewState {
		t.Helper()
		rec := d.send(t, http.MethodPost, d.f.path("/links/preview"), `{"links":["`+page+`"]}`, token, d.proving)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out apigen.LinkPreviewList
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out.Previews[0].State
	}
	full := d.issueFor(t, d.bot, org.ActionTaskRead, org.ActionDocumentRead)
	assert.Equal(t, apigen.LinkPreviewRead, state(t, full))
	assert.Equal(t, apigen.LinkPreviewHidden, state(t, d.issueFor(t, d.bot, org.ActionTaskRead)))

	for name, service := range map[string]oneService{
		"that fails": {fail: errors.New("away")},
		"too slow":   {hang: true},
	} {
		d.f.server.WithService(orgservice.Cowork, service)
		asked := time.Now()
		assert.Equal(t, apigen.LinkPreviewUnavailable, state(t, full), name)
		assert.Less(t, time.Since(asked), 10*time.Second, name)
	}
}

// A run nobody wrote the turn of is given no words of what is marked,
// which the answer counts by link; any other run is marked by them.
func TestLinkPreview_ARunIsHeldByTheMarkOfWhatALinkLeadsTo(t *testing.T) {
	d, tasks := newRunTasks(t)
	theirPage, cleanOne := uuid.NewString(), uuid.NewString()
	theirTask, cleanTask := taskOf(1, true), taskOf(1, false)
	theirTask.ID, cleanTask.ID = uuid.NewString(), uuid.NewString()
	d.f.server.WithService(orgservice.Cowork, oneService{marked: theirPage})
	link := func(kind, id string) string { return "grn:" + d.f.slug + "/iam/" + kind + "/" + id }
	ask := func(run botrun.Standing, links ...string) ([]apigen.LinkPreviewState, string) {
		t.Helper()
		body, err := json.Marshal(apigen.LinkPreviewRequest{Links: links})
		require.NoError(t, err)
		rec := d.as(t, run, http.MethodPost, "/links/preview", string(body))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var states []apigen.LinkPreviewState
		for _, p := range decodeBody[apigen.LinkPreviewList](t, rec).Previews {
			if p.State != apigen.LinkPreviewRead {
				assert.Nil(t, p.Title)
				assert.Nil(t, p.ChangedAt)
			}
			states = append(states, p.State)
		}
		return states, rec.Header().Get(leftOut)
	}
	read, hidden := apigen.LinkPreviewRead, apigen.LinkPreviewHidden

	for name, c := range map[string]struct {
		theirs, clean string
		listed        task.State
		cleanListed   task.State
	}{
		"a page": {theirs: link("document", theirPage), clean: link("document", cleanOne)},
		"a task": {
			theirs: link("task", theirTask.ID), clean: link("task", cleanTask.ID),
			listed: theirTask, cleanListed: cleanTask,
		},
	} {
		tasks.listed = []task.State{c.listed}
		states, left := ask(byItself, c.theirs, c.theirs)
		assert.Equal(t, []apigen.LinkPreviewState{hidden, hidden}, states, name)
		assert.Equal(t, "2", left, name)
		assert.Empty(t, d.held.marked, name)

		states, left = ask(byPerson, c.theirs)
		assert.Equal(t, []apigen.LinkPreviewState{read}, states, name)
		assert.Empty(t, left, name)
		assert.NotEmpty(t, d.held.marked, name)

		tasks.listed = []task.State{c.cleanListed}
		for who, run := range map[string]botrun.Standing{"by itself": byItself, "by a person": byPerson} {
			states, left = ask(run, c.clean)
			assert.Equal(t, []apigen.LinkPreviewState{read}, states, "%s %s", name, who)
			assert.Empty(t, left, "%s %s", name, who)
			assert.Empty(t, d.held.marked, "%s %s", name, who)
		}
	}
}

// A delegated token links a page only with the scope to read pages: one
// without it is refused as a page that is not there.
func TestTaskLinks_ATokenWithoutTheScopeToReadPagesLinksNone(t *testing.T) {
	d, tasks := newRunTasks(t)
	tasks.now, tasks.written = taskOf(4, false), taskOf(5, false)
	path := d.f.path("/tasks/" + tasks.now.ID + "/links")
	body := `{"version":4,"link":"grn:` + d.f.slug + `/iam/document/` + uuid.NewString() + `"}`
	without := d.issueFor(t, d.bot, org.ActionTaskRead, org.ActionTaskWrite)
	rec := d.send(t, http.MethodPost, path, body, without, d.proving)
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.Zero(t, tasks.writes)
	with := d.issueFor(t, d.bot, org.ActionTaskRead, org.ActionTaskWrite, org.ActionDocumentRead)
	rec = d.send(t, http.MethodPost, path, body, with, d.proving)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
