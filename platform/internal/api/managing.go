package api

import (
	"bytes"
	"context"
	"io"
	"maps"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// managing are the operations that change who is in an organization, or
// what they may do there, and whether each takes a right away. Such an
// operation reads who asks by manager, and its write is held to what was
// asked (orgfence). Deleting an organization is none: it goes on for
// minutes, and its first and its last write are held by themselves
// (heldTo).
var managing = map[string]bool{
	"PATCH /v1/orgs/{org}":        false,
	"PUT /v1/orgs/{org}/services": false,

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

	"POST /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations":                 false,
	"PUT /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations/{declaration}":    false,
	"DELETE /v1/orgs/{org}/installations/{installation}/instances/{instance}/declarations/{declaration}": true,

	"PUT /v1/orgs/{org}/bots/{bot}/switch-off":               true,
	"DELETE /v1/orgs/{org}/bots/{bot}/switch-off":            false,
	"PUT /v1/orgs/{org}/connections/{connection}/allow-list": false,
	"DELETE /v1/orgs/{org}/connections/{connection}":         true,
	"PUT /v1/orgs/{org}/trust-policy":                        false,
	"DELETE /v1/orgs/{org}/trust-policy":                     false,

	"POST /v1/orgs/{org}/apps":                    false,
	"PATCH /v1/orgs/{org}/apps/{app}":             false,
	"DELETE /v1/orgs/{org}/apps/{app}":            true,
	"POST /v1/orgs/{org}/apps/{app}/keys":         false,
	"DELETE /v1/orgs/{org}/apps/{app}/keys/{kid}": true,

	"POST /v1/orgs/{org}/installations":                              false,
	"DELETE /v1/orgs/{org}/installations/{installation}":             true,
	"POST /v1/orgs/{org}/installations/{installation}/accept":        false,
	"PUT /v1/orgs/{org}/installations/{installation}/bot-hosting":    false,
	"DELETE /v1/orgs/{org}/installations/{installation}/bot-hosting": true,

	"POST /v1/orgs/{org}/installations/{installation}/instances":                               false,
	"PATCH /v1/orgs/{org}/installations/{installation}/instances/{instance}":                   false,
	"DELETE /v1/orgs/{org}/installations/{installation}/instances/{instance}":                  true,
	"POST /v1/orgs/{org}/installations/{installation}/instances/{instance}/registration-token": false,
	"DELETE /v1/orgs/{org}/installations/{installation}/instances/{instance}/keys/{kid}":       true,

	"POST /v1/orgs/{org}/operators":                               false,
	"PATCH /v1/orgs/{org}/operators/{operator}":                   false,
	"DELETE /v1/orgs/{org}/operators/{operator}":                  true,
	"PUT /v1/orgs/{org}/operators/{operator}/manager":             false,
	"POST /v1/orgs/{org}/operators/{operator}/keys":               false,
	"DELETE /v1/orgs/{org}/operators/{operator}/keys/{kid}":       true,
	"PUT /v1/orgs/{org}/operators/{operator}/delegation":          false,
	"DELETE /v1/orgs/{org}/operators/{operator}/delegation":       true,
	"PUT /v1/orgs/{org}/operators/{operator}/control-endpoint":    false,
	"DELETE /v1/orgs/{org}/operators/{operator}/control-endpoint": false,

	"POST /v1/orgs/{org}/kept-secrets/{keptSecret}/take": false,

	"POST /v1/orgs/{org}/seats":                                false,
	"PATCH /v1/orgs/{org}/seats/{seat}":                        false,
	"DELETE /v1/orgs/{org}/seats/{seat}":                       true,
	"PUT /v1/orgs/{org}/seats/{seat}/terms":                    false,
	"DELETE /v1/orgs/{org}/seats/{seat}/bot":                   true,
	"POST /v1/orgs/{org}/seats/{seat}/rights":                  false,
	"DELETE /v1/orgs/{org}/seats/{seat}/rights/{right}":        true,
	"POST /v1/orgs/{org}/seat-requests":                        false,
	"DELETE /v1/orgs/{org}/seat-requests/{request}":            true,
	"POST /v1/orgs/{org}/seat-requests/{request}/acceptance":   false,
	"POST /v1/orgs/{org}/seat-applications/{request}/approval": false,
	"POST /v1/orgs/{org}/seat-applications/{request}/refusal":  true,

	"POST /v1/orgs/{org}/registered-bots/{bot}/approval": false,
	"DELETE /v1/orgs/{org}/registered-bots/{bot}":        true,

	"POST /v1/orgs/{org}/skills/public":           false,
	"POST /v1/orgs/{org}/skills/{skill}/versions": false,
	"PATCH /v1/orgs/{org}/skills/{skill}":         false,
	"DELETE /v1/orgs/{org}/skills/{skill}":        true,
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

// heldTo runs write as Managing runs an operation, for a part of a
// request that manages organization and cannot be run again as a whole.
func (s *Server) heldTo(r *http.Request, organization grn.GRN, write func(r *http.Request) error) error {
	if s.fence == nil {
		return write(r)
	}
	var wrote error
	if err := s.fence.Run(r.Context(), organization, false, func(ctx context.Context, _ *orgfence.Change) {
		wrote = write(r.WithContext(ctx))
	}); err != nil {
		return err
	}
	return wrote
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

// asker reads who asks for an operation, and what its address names:
// manager for one of managing, and reader for any other.
type asker func(r *http.Request, of ...grn.GRN) (*user.User, error)

func (s *Server) reader(r *http.Request, _ ...grn.GRN) (*user.User, error) {
	return s.currentUser(r)
}

// manager is who asks for an operation of managing, and what its address
// names. It waits until the policy service has what it was told of them,
// so it comes before the first question. Who is not in the organization
// is refused before that, since how long it takes says what is being
// changed there. What the address names is waited for once a question was
// allowed (evaluate), for the same reason.
func (s *Server) manager(r *http.Request, of ...grn.GRN) (*user.User, error) {
	return s.managedBy(r, s.currentUser, of...)
}

// managingActor is manager for an operation that says itself why a bot
// may not ask for it (actor).
func (s *Server) managingActor(r *http.Request) (*user.User, error) {
	return s.managedBy(r, s.actor)
}

func (s *Server) managedBy(r *http.Request, who func(*http.Request) (*user.User, error), of ...grn.GRN) (*user.User, error) {
	// Before the first question, which who asked in a chat turn bounds.
	if err := asking.Manages(r.Context()); err != nil {
		return nil, err
	}
	u, err := who(r)
	if err != nil || s.fence == nil {
		return u, err
	}
	c := orgfence.In(r.Context())
	if c == nil {
		return nil, errorx.New(errorx.KindInternal, "an operation that manages an organization and is not in managing")
	}
	if _, err := s.callerIn(r, c.Org, u); err != nil {
		return nil, err
	}
	askers := []grn.GRN{u.GRN}
	if !u.OnBehalfOf.IsZero() {
		askers = append(askers, u.OnBehalfOf)
	}
	askers = append(askers, asking.Askers(r.Context())...)
	return u, s.fence.Ask(r.Context(), askers, of...)
}

// restsOn says whom or what else what is asked next rests on, which a
// body names.
func (s *Server) restsOn(r *http.Request, of ...grn.GRN) error {
	if s.fence == nil || len(of) == 0 {
		return nil
	}
	return s.fence.RestsOn(r.Context(), of...)
}

// hold holds an operation of managing whose first write is one of the
// policy service to what was asked (orgfence.Fence.Hold).
func (s *Server) hold(r *http.Request) error {
	if s.fence == nil {
		return nil
	}
	return s.fence.Hold(r.Context())
}

// restsOnPages says which pages what is asked next rests on, by their
// identifiers.
func (s *Server) restsOnPages(r *http.Request, ids ...string) error {
	if s.fence == nil {
		return nil
	}
	return s.fence.RestsOnPages(r.Context(), ids...)
}
