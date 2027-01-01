package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
	"github.com/garamsh/garam-server/platform/internal/product"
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

func (fileOrgs) Erasing(context.Context, grn.GRN) (bool, error) { return false, nil }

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

func (*keptFiles) HoldPiece(document.Way, grn.GRN, string, string) (func(), error) {
	return func() {}, nil
}

func (*keptFiles) Trail(context.Context, grn.GRN, string) ([]document.Crumb, error) {
	return []document.Crumb{{Title: "report.pdf"}}, nil
}

func (*keptFiles) ParentSheets(context.Context, grn.GRN, []string) (map[string]*cowork.Sheet, error) {
	return nil, nil
}

func (*keptFiles) Own(context.Context, grn.GRN, string, []string) (map[string]document.Own, error) {
	return nil, nil
}

func (*keptFiles) CommentsStates(context.Context, grn.GRN, []string) (map[string]document.CommentsState, error) {
	return nil, nil
}

// keptOrderFiles is the slice of product.Market an order file's upload
// reaches, and hands the file it is given to files.
type keptOrderFiles struct {
	product.Market
	files *keptFiles
}

func (keptOrderFiles) Order(_ context.Context, id string) (product.Order, error) {
	return product.Order{ID: id, Maker: grn.Org("acme")}, nil
}

func (s keptOrderFiles) Upload(_ context.Context, _ string, u product.Upload) (product.File, error) {
	s.files.kept = u.Data
	return product.File{Name: u.Name}, nil
}

func (s keptOrderFiles) AddResult(_ context.Context, _ string, u product.Upload) (product.File, error) {
	s.files.kept = u.Data
	return product.File{Name: u.Name}, nil
}

// TestAPIHandler_TakesAFileOfUpTo8MiB holds that the handler `serve
// api` answers with hands a file of the Cowork or of an order, of up to
// 8 MiB, to the store whole and answers a larger one 413, while the
// bound of every other route stays 1 MiB.
func TestAPIHandler_TakesAFileOfUpTo8MiB(t *testing.T) {
	const mib = 1 << 20
	const base = "/v1/orgs/acme/cowork"
	const id = "0190f3a4-7c1e-7b2a-9d3e-5f6a7b8c9d0e"
	const tooLarge = "the request body is larger than a request may carry"
	files := &keptFiles{}
	srv := api.NewServer(fileUsers{}, fileOrgs{}, nil, nil, nil,
		fileSessions{writer: grn.New("root", user.ServiceType, "writer")},
		nil, nil, nil, nil, allowAll{}, nil, api.Config{}).WithCowork(files).WithMarket(keptOrderFiles{files: files})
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

	// A Cowork file and an order's are each refused in their route's words.
	const fileTooLarge = "a file is at most 8 MiB"
	const coworkTooLarge = "a file is at most 8388608 bytes"
	tests := []struct {
		name, method, path string
		status             int
		refusal            string
	}{
		{"cowork page", http.MethodPut, base + "/pages/" + id + "/file?version=1", http.StatusOK, coworkTooLarge},
		{"cowork node", http.MethodPut, base + "/nodes/" + id + "/file", http.StatusOK, coworkTooLarge},
		{"order document", http.MethodPost, "/v1/store/files?name=a.txt", http.StatusCreated, fileTooLarge},
		{"order result", http.MethodPost, "/v1/orgs/acme/product-orders/" + id + "/files?name=a.txt", http.StatusCreated, fileTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, size := range []int{3 * mib, 8 * mib} {
				file := bytes.Repeat([]byte("garam"), size/5+1)[:size]
				status, detail := send(t, tt.method, tt.path, file)
				assert.Equal(t, tt.status, status, "%d bytes: %s", size, detail)
				assert.True(t, bytes.Equal(file, files.kept), "%d bytes sent, %d kept", size, len(files.kept))
			}
			for _, size := range []int{8*mib + 1, 9 * mib} {
				status, detail := send(t, tt.method, tt.path, make([]byte, size))
				assert.Equal(t, http.StatusRequestEntityTooLarge, status, "%d bytes", size)
				assert.Equal(t, tt.refusal, detail)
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

// erasingOrgs says every organization is being erased.
type erasingOrgs struct{ fileOrgs }

func (erasingOrgs) Erasing(context.Context, grn.GRN) (bool, error) { return true, nil }

// TestAPIHandler_RefusesTheRoutesOfAnOrganizationBeingErased holds that
// the handler `serve api` answers with closes an organization as its
// erasing begins (ADR-0467 decision 15).
func TestAPIHandler_RefusesTheRoutesOfAnOrganizationBeingErased(t *testing.T) {
	srv := api.NewServer(fileUsers{}, erasingOrgs{}, nil, nil, nil,
		fileSessions{writer: grn.New("root", user.ServiceType, "writer")},
		nil, nil, nil, nil, allowAll{}, nil, api.Config{})
	var out lines
	server := httptest.NewServer(recordingObservability(&out).apiHandler(srv, nil))
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/v1/orgs/acme/members", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer session")
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "org.deleting")
}
