package api

import (
	"bytes"
	"context"
	"io"
	"maps"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// managing are the operations that change who is in an organization, or
// what they may do there, and whether each takes a right away. Such an
// operation reads who asks by manager, and its write is held to what was
// asked (orgfence). Deleting an organization is none: it goes on for
// minutes and asks for the right again before each of its steps.
var managing = map[string]bool{
	"PATCH /v1/orgs/{org}": false,

	"PATCH /v1/orgs/{org}/members/{member}":             false,
	"DELETE /v1/orgs/{org}/members/{member}":            true,
	"PUT /v1/orgs/{org}/members/{member}/suspension":    true,
	"DELETE /v1/orgs/{org}/members/{member}/suspension": false,
	"POST /v1/orgs/{org}/leave":                         true,
	"POST /v1/orgs/{org}/transfer-ownership":            false,

	"POST /v1/orgs/{org}/invitations":                false,
	"DELETE /v1/orgs/{org}/invitations/{invitation}": true,

	"POST /v1/orgs/{org}/groups":                             false,
	"PATCH /v1/orgs/{org}/groups/{group}":                    false,
	"DELETE /v1/orgs/{org}/groups/{group}":                   false,
	"POST /v1/orgs/{org}/groups/{group}/members":             false,
	"DELETE /v1/orgs/{org}/groups/{group}/members/{member}":  true,
	"PUT /v1/orgs/{org}/groups/{group}/grants":               false,
	"DELETE /v1/orgs/{org}/groups/{group}/grants/{resource}": true,

	"POST /v1/orgs/{org}/projects":                              false,
	"PATCH /v1/orgs/{org}/projects/{project}":                   false,
	"DELETE /v1/orgs/{org}/projects/{project}":                  false,
	"POST /v1/orgs/{org}/projects/{project}/members":            false,
	"DELETE /v1/orgs/{org}/projects/{project}/members/{member}": true,
}

// Manages is whether the operation of a route is one of managing, and
// whether it takes a right away.
func Manages(pattern string) (manages, takesAway bool) {
	takesAway, manages = managing[pattern]
	return manages, takesAway
}

// WithFence holds the changes of an organization to what was asked about
// them. Its middleware Managing has to stand around the routes.
func (s *Server) WithFence(fence *orgfence.Fence) *Server {
	s.fence = fence
	return s
}

// Managing runs an operation that manages an organization, and runs it
// again where what it was asked about changed before it wrote.
func (s *Server) Managing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manages, takesAway := Manages(r.Pattern)
		if s.fence == nil || !manages {
			next.ServeHTTP(w, r)
			return
		}
		body, unread := io.ReadAll(r.Body)
		header := w.Header().Clone()
		err := s.fence.Run(r.Context(), orgGRN(r.PathValue("org")), takesAway, func(ctx context.Context, c *orgfence.Change) {
			clear(w.Header())
			maps.Copy(w.Header(), header)
			again := r.WithContext(ctx)
			again.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), failing{unread}))
			next.ServeHTTP(&attempt{ResponseWriter: w, change: c}, again)
		})
		if err != nil {
			clear(w.Header())
			maps.Copy(w.Header(), header)
			writeError(w, err)
		}
	})
}

// failing is the end of a body that could not be read to its end.
type failing struct{ err error }

func (f failing) Read([]byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return 0, io.EOF
}

// attempt answers a request, unless it is going to be run again.
type attempt struct {
	http.ResponseWriter
	change *orgfence.Change
}

func (a *attempt) WriteHeader(status int) {
	if !a.change.Moved() {
		a.ResponseWriter.WriteHeader(status)
	}
}

func (a *attempt) Write(p []byte) (int, error) {
	if a.change.Moved() {
		return len(p), nil
	}
	return a.ResponseWriter.Write(p)
}

// RecordCause implements causeRecorder.
func (a *attempt) RecordCause(err error) {
	if to, ok := a.ResponseWriter.(causeRecorder); ok && !a.change.Moved() {
		to.RecordCause(err)
	}
}

// RequestPath implements requestPather.
func (a *attempt) RequestPath() string {
	if of, ok := a.ResponseWriter.(requestPather); ok {
		return of.RequestPath()
	}
	return ""
}

// manager is who asks for an operation of managing, and about whom or
// what. It waits until the policy service has what it was told of them,
// so it comes before the first question.
func (s *Server) manager(r *http.Request, of ...grn.GRN) (*user.User, error) {
	u, err := s.currentUser(r)
	if err != nil || s.fence == nil {
		return u, err
	}
	who := []grn.GRN{u.GRN}
	if !u.OnBehalfOf.IsZero() {
		who = append(who, u.OnBehalfOf)
	}
	if err := s.fence.Ask(r.Context(), who...); err != nil {
		return nil, err
	}
	return u, s.restsOn(r, of...)
}

// restsOn says whom or what else what is asked next rests on, which a
// body names.
func (s *Server) restsOn(r *http.Request, of ...grn.GRN) error {
	if s.fence == nil || len(of) == 0 {
		return nil
	}
	return s.fence.RestsOn(r.Context(), of...)
}
