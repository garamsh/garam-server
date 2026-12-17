package machineapi

import (
	"context"
	"net/http"
	"net/url"
	"time"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// DefaultCluster is what the operator the deployment registered reads:
// [app.DefaultCluster] satisfies it.
type DefaultCluster interface {
	Instances(ctx context.Context, caller grn.GRN, cursor string, limit int) ([]*app.Instance, string, error)
	Registration(ctx context.Context, caller, instance grn.GRN) (*app.Instance, string, time.Time, error)
}

// defaultInstancePage is the page a list without a limit answers.
const defaultInstancePage = 100

// WithDefaultCluster gives the server the service behind the default
// cluster's two routes (ADR-0246 decision 3). A server without it
// answers them unavailable.
func (s *Server) WithDefaultCluster(d DefaultCluster) *Server {
	s.defaultCluster = d
	return s
}

// ListDefaultClusterInstances answers a page of the default instances
// of every organization to the operator the deployment registered, and
// 403 to any other caller. It hands out GRNs and no organization's
// data.
func (s *Server) ListDefaultClusterInstances(w http.ResponseWriter, r *http.Request, params machinegen.ListDefaultClusterInstancesParams) {
	caller, ok := caller(w, r)
	if !ok {
		return
	}
	if s.defaultCluster == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the default cluster is not configured"))
		return
	}
	cursor, limit := "", defaultInstancePage
	if params.After != nil {
		cursor = *params.After
	}
	if params.Limit != nil {
		limit = *params.Limit
	}
	instances, next, err := s.defaultCluster.Instances(r.Context(), caller, cursor, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	out := machinegen.DefaultClusterInstances{Instances: make([]machinegen.DefaultClusterInstance, 0, len(instances))}
	for _, i := range instances {
		out.Instances = append(out.Instances, defaultInstanceBody(i))
	}
	if next != "" {
		out.Next = &next
	}
	writeJSON(w, http.StatusOK, out)
}

// IssueDefaultClusterRegistrationToken answers a registration token
// for one default instance to the operator the deployment registered.
// The answer, and a refusal of a caller who is not that operator, are
// events in the audit of the instance's organization.
func (s *Server) IssueDefaultClusterRegistrationToken(w http.ResponseWriter, r *http.Request, instance machinegen.DefaultClusterInstanceGrn) {
	caller, ok := caller(w, r)
	if !ok {
		return
	}
	if s.defaultCluster == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the default cluster is not configured"))
		return
	}
	raw, err := url.PathUnescape(instance)
	if err != nil {
		raw = instance
	}
	g, err := grn.Parse(raw)
	if err != nil || !app.IsInstanceGRN(g) {
		writeError(w, errorx.New(errorx.KindNotFound, "no such default-cluster instance"))
		return
	}
	i, token, expiresAt, err := s.defaultCluster.Registration(r.Context(), caller, g)
	if err != nil {
		if errorx.IsKind(err, errorx.KindPermissionDenied) {
			s.refusedCredential(r, g, audit.CredentialInstanceRegistrationToken, audit.ActionIssue, err)
		}
		writeError(w, err)
		return
	}
	s.auditCredential(r, audit.CredentialIssued(i.GRN, audit.CredentialInstanceRegistrationToken, audit.ActionIssue,
		"", audit.Validity{NotAfter: expiresAt}, false))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, machinegen.DefaultClusterRegistration{
		Instance: defaultInstanceBody(i), RegistrationToken: token, ExpiresAt: expiresAt})
}

func defaultInstanceBody(i *app.Instance) machinegen.DefaultClusterInstance {
	body := machinegen.DefaultClusterInstance{Grn: i.GRN.String()}
	if i.User != (grn.GRN{}) {
		user := i.User.String()
		body.UserGrn = &user
		return body
	}
	org := i.Organization.String()
	body.OrgGrn = &org
	return body
}
