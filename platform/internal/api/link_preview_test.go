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
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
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
	fail error
	hang bool
}

func (s oneService) Previews(ctx context.Context, _ grn.GRN, ids []string) (map[string]orgservice.Preview, error) {
	if s.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := map[string]orgservice.Preview{}
	for _, id := range ids {
		out[id] = orgservice.Preview{Title: "Menu", Kind: "page"}
	}
	return out, s.fail
}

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
