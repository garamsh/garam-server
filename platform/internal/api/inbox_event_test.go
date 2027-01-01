package api_test

import (
	"context"
	"net/http"
	"slices"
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
)

// eventTasks answers a bot's Inbox the rows of events of its
// organization and those of no organization.
type eventTasks struct {
	*runTasks
	outside []task.InboxGroup
}

func (s eventTasks) Inbox(_ context.Context, org grn.GRN, _ task.InboxListing) (task.InboxPage, error) {
	if org.IsZero() {
		return task.InboxPage{Groups: slices.Clone(s.outside)}, nil
	}
	return task.InboxPage{Groups: slices.Clone(s.inbox)}, nil
}

func (eventTasks) ActiveOf(_ context.Context, _ grn.GRN, whom []string) ([]string, error) {
	return whom, nil
}

// eventPages is a service answering what event rows are read from.
type eventPages struct {
	orgservice.Service
	pages, copies map[string]orgservice.Preview
	comments      map[string]orgservice.Comment
}

func held(of map[string]orgservice.Preview, ids []string) map[string]orgservice.Preview {
	out := map[string]orgservice.Preview{}
	for _, id := range ids {
		if p, there := of[id]; there {
			out[id] = p
		}
	}
	return out
}

func (s eventPages) Previews(_ context.Context, _ grn.GRN, ids []string) (map[string]orgservice.Preview, error) {
	return held(s.pages, ids), nil
}

func (s eventPages) CopyPreviews(_ context.Context, _ string, ids []string) (map[string]orgservice.Preview, error) {
	return held(s.copies, ids), nil
}

func (s eventPages) SaidComments(_ context.Context, _ grn.GRN, ids []string) (map[string]orgservice.Comment, error) {
	out := map[string]orgservice.Comment{}
	for _, id := range ids {
		if c, there := s.comments[id]; there {
			out[id] = c
		}
	}
	return out, nil
}

func (s eventPages) Sharers(context.Context, string, []string) (map[string]string, error) {
	return nil, nil
}

// An event row is held by the mark of its page and of its comment, of an
// organization and of none, and gives a token without the scope to read
// pages neither title nor words.
func TestRun_AnEventRowIsHeldByItsPageAndCommentAndItsScope(t *testing.T) {
	d, tasks := newRunTasks(t)
	clean, theirs, said, copied := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ours, outsideSaid := uuid.NewString(), uuid.NewString()
	row := func(kind, locator string) task.InboxRow {
		return task.InboxRow{
			ID: uuid.NewString(), At: time.Now(), OfType: task.OfEvent,
			Event: &task.InboxEvent{Kind: kind, Locator: locator},
		}
	}
	group := func(name, id string, r task.InboxRow) task.InboxGroup {
		return task.InboxGroup{Link: "grn:" + name + "/iam/document/" + id, Rows: []task.InboxRow{r}}
	}
	tasks.inbox = []task.InboxGroup{
		group(d.f.slug, clean, row(orgservice.Mentioned, "comment="+ours)),
		group(d.f.slug, theirs, row(orgservice.Shared, "")),
		group(d.f.slug, said, row(orgservice.Replied, "comment="+outsideSaid)),
	}
	d.f.server.WithTasks(eventTasks{runTasks: tasks, outside: []task.InboxGroup{
		group(grn.RootOwner, copied, row(orgservice.Shared, "")),
	}}).WithService(orgservice.Cowork, eventPages{
		pages: map[string]orgservice.Preview{
			clean: {Title: "Our page"}, theirs: {Title: "Their page", Outside: true}, said: {Title: "Said on"},
		},
		copies: map[string]orgservice.Preview{copied: {Title: "Their copy", Outside: true}},
		comments: map[string]orgservice.Comment{
			ours:        {On: clean, Body: "Our words"},
			outsideSaid: {On: said, Body: "Their words", Outside: true},
		},
	})
	path := "/bots/" + d.slug + "/inbox"

	rec := d.as(t, byItself, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.Inbox](t, rec).Rows, 1)
	assert.Contains(t, rec.Body.String(), "Our words")
	assert.NotContains(t, rec.Body.String(), "Their")
	assert.Equal(t, "3", rec.Header().Get(leftOut))

	rec = d.as(t, byPerson, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, decodeBody[apigen.Inbox](t, rec).Rows, 4)
	assert.Contains(t, rec.Body.String(), "Their copy")

	run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner}
	d.runs.standing[run.ID] = run
	rec = d.send(t, http.MethodGet, d.f.path(path), "", d.issueRun(t, run.ID, org.ActionTaskRead), d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rows := decodeBody[apigen.Inbox](t, rec).Rows
	require.Len(t, rows, 4)
	for _, r := range rows {
		assert.Equal(t, apigen.LinkPreviewHidden, r.Preview, r.Link)
		assert.Nil(t, r.Title, r.Link)
		assert.Nil(t, r.Line, r.Link)
	}
}
