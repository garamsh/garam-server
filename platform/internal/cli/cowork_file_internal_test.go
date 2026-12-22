package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// Internal: apiHandler is the composition root's, and no exported
// function answers it.

type fileUsers struct{ user.Store }

func (fileUsers) Get(_ context.Context, g grn.GRN) (*user.User, error) {
	return user.New(g, "writer"), nil
}

type fileSessions struct {
	authn.SessionStore
	writer grn.GRN
}

func (s fileSessions) Get(context.Context, string) (*authn.Session, error) {
	return authn.NewSession(s.writer, time.Hour), nil
}

type fileOrgs struct{ org.Store }

func (fileOrgs) GetMember(_ context.Context, _, member grn.GRN) (*org.Membership, error) {
	return &org.Membership{User: member, Role: org.RoleMember}, nil
}

type allowAll struct{}

func (allowAll) Evaluate(context.Context, policydecision.Question) (policydecision.Decision, error) {
	return policydecision.Decision{Allowed: true}, nil
}

func (allowAll) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	out := make([]policydecision.Decision, len(qs))
	for i := range out {
		out[i].Allowed = true
	}
	return out, nil
}

// keptFiles is the slice of document.NodeStore a file's upload reaches,
// and holds the last file it was given.
type keptFiles struct {
	document.NodeStore
	kept []byte
}

func (s *keptFiles) PutFile(_ context.Context, _ grn.GRN, _, id string, _ int, data []byte) (document.Node, error) {
	s.kept = data
	return document.Node{ID: id, Title: "report.pdf", Kind: document.NodeFile}, nil
}

func (*keptFiles) Trail(context.Context, grn.GRN, string) ([]string, error) {
	return []string{"report.pdf"}, nil
}

func (*keptFiles) ParentSheets(context.Context, grn.GRN, []string) (map[string]*cowork.Sheet, error) {
	return nil, nil
}

func (*keptFiles) Own(context.Context, grn.GRN, []string) (map[string]bool, error) {
	return nil, nil
}

func (*keptFiles) CommentsStates(context.Context, grn.GRN, []string) (map[string]document.CommentsState, error) {
	return nil, nil
}

// TestAPIHandler_TakesACoworkFileOfUpTo8MiB holds that the handler
// `serve api` answers with hands a Cowork file of up to 8 MiB to the
// store whole and answers a larger one 413, while the bound of every
// other route stays 1 MiB.
func TestAPIHandler_TakesACoworkFileOfUpTo8MiB(t *testing.T) {
	const mib = 1 << 20
	const base = "/v1/orgs/acme/cowork"
	const id = "0190f3a4-7c1e-7b2a-9d3e-5f6a7b8c9d0e"
	const tooLarge = "the request body is larger than a request may carry"
	files := &keptFiles{}
	srv := api.NewServer(fileUsers{}, fileOrgs{}, nil, nil, nil,
		fileSessions{writer: grn.New("root", user.ServiceType, "writer")},
		nil, nil, nil, nil, allowAll{}, nil, api.Config{}).WithCowork(files)
	var out lines
	server := httptest.NewServer(recordingObservability(&out).apiHandler(srv, nil))
	defer server.Close()
	send := func(t *testing.T, method, path string, body []byte) (int, string) {
		t.Helper()
		files.kept = nil
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer session")
		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		var problem struct {
			Detail string `json:"detail"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&problem))
		return resp.StatusCode, problem.Detail
	}

	for name, path := range map[string]string{
		"page": base + "/pages/" + id + "/file?version=1",
		"node": base + "/nodes/" + id + "/file",
	} {
		t.Run(name, func(t *testing.T) {
			for _, size := range []int{3 * mib, 8 * mib} {
				file := bytes.Repeat([]byte("garam"), size/5+1)[:size]
				status, detail := send(t, http.MethodPut, path, file)
				assert.Equal(t, http.StatusOK, status, "%d bytes: %s", size, detail)
				assert.True(t, bytes.Equal(file, files.kept), "%d bytes sent, %d kept", size, len(files.kept))
			}
			for _, size := range []int{8*mib + 1, 9 * mib} {
				status, detail := send(t, http.MethodPut, path, make([]byte, size))
				assert.Equal(t, http.StatusRequestEntityTooLarge, status, "%d bytes", size)
				assert.Equal(t, tooLarge, detail)
				assert.Nil(t, files.kept, "a refused file is not kept")
			}
		})
	}

	t.Run("another route", func(t *testing.T) {
		title := func(size int) []byte {
			frame := `{"title":""}`
			return []byte(`{"title":"` + string(bytes.Repeat([]byte("a"), size-len(frame))) + `"}`)
		}
		path := base + "/pages/" + id
		status, detail := send(t, http.MethodPatch, path, title(mib+1))
		assert.Equal(t, http.StatusRequestEntityTooLarge, status)
		assert.Equal(t, tooLarge, detail)

		status, detail = send(t, http.MethodPatch, path, title(mib))
		assert.Equal(t, http.StatusBadRequest, status, "the control: a body at the bound is read, and refused for its missing version")
		assert.NotEqual(t, tooLarge, detail)
	})
}
