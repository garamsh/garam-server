package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// How often one address, and one network of them, may hand in a leaving
// without a session, and how many of each this process counts at once.
const (
	LeavingsAMinute         = 10
	LeavingsAMinuteANetwork = 60
	leavingAddressesKept    = 10_000
)

// The most one page of a list's entries, and of its devices, holds.
const (
	remoteEntriesPerPage = 100
	remoteDevicesPerPage = 100
)

// errNoRoute is answered as a path that does not exist is, so that the
// account cannot tell the two apart.
var errNoRoute = errors.New("no such route")

// errNotAnApps refuses a browser's session what only an app's does: an
// app's is bound to a key.
var errNotAnApps = errorx.New(errorx.KindPermissionDenied,
	"only an app signed in on a computer or a phone does this")

var errNotRemoteSession = errorx.New(errorx.KindPermissionDenied,
	"a person's devices are reached from their browser or one of their apps")

// remoteDevices is what the routes of a person's devices are served
// from.
type remoteDevices struct {
	service *device.Service
	// leavings bounds how often one address takes a browser out without
	// a session.
	leavings startBounds
	streams  RemoteStreams
	open     openStreams
	// wakes is nil where no phone is woken.
	wakes RemoteWakes
	// accounts are those alone the routes are served to; nil is
	// everyone, and an empty one no one.
	accounts map[grn.GRN]bool
}

// opensTo is whether owner is served the routes of their devices.
func (d *remoteDevices) opensTo(owner grn.GRN) bool {
	return d.accounts == nil || d.accounts[owner]
}

// opensToLeaving is whether the account a leaving names is served. One
// that names none is left to the service, which takes nothing of it.
func (d *remoteDevices) opensToLeaving(leaving remote.Signed) bool {
	var said remote.Leaving
	if json.Unmarshal(leaving.Document, &said) != nil {
		return true
	}
	owner, err := grn.Parse(said.Account)
	return err != nil || d.opensTo(owner)
}

// RemoteStreams is what a device's stream is served from.
type RemoteStreams struct {
	Changes device.Changes
	// Asks tells the requests to a PC and their answers.
	Asks device.Asks
	// AskWait is how long a request waits for its answer, and AskBeat how
	// often the stream for requests writes.
	AskWait, AskBeat time.Duration
	// Beat is how often a stream writes a line with nothing in it and
	// reads what an announcement may have missed.
	Beat time.Duration
	// Stopping ends every stream once closed, so that none holds up the
	// process's end.
	Stopping <-chan struct{}
}

// WithRemoteDevices serves the routes of the remote tag (garam
// ADR-0447). A server without it has none of them.
func (s *Server) WithRemoteDevices(service *device.Service, streams RemoteStreams) *Server {
	s.remote = &remoteDevices{service: service, streams: streams, open: openStreams{of: map[grn.GRN]int{}},
		leavings: boundsPerClient(
			LeavingsAMinute, LeavingsAMinuteANetwork, time.Minute, leavingAddressesKept, time.Now)}
	return s
}

// WithRemoteAccounts serves the routes of a person's devices to
// accounts alone, and to no one where there are none. It follows
// WithRemoteDevices.
func (s *Server) WithRemoteAccounts(accounts []grn.GRN) *Server {
	s.remote.accounts = map[grn.GRN]bool{}
	for _, account := range accounts {
		s.remote.accounts[account] = true
	}
	return s
}

// RemoteWakes takes a host's ask that a phone be woken, and waits for no
// push.
type RemoteWakes interface {
	Ask(owner grn.GRN, from, to remote.Hash)
}

// WithRemoteWakes wakes phones. It follows WithRemoteDevices, without
// which there is nothing to wake.
func (s *Server) WithRemoteWakes(wakes RemoteWakes) *Server {
	s.remote.wakes = wakes
	return s
}

// Router is mux, which takes no route of a person's devices where the
// server does not serve them: such a path then answers as any that does
// not exist, whatever is sent to it.
func (s *Server) Router(mux *http.ServeMux) apigen.ServeMux {
	if s.remote != nil {
		return mux
	}
	return withoutRemote{mux}
}

type withoutRemote struct{ *http.ServeMux }

func (m withoutRemote) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	_, path, _ := strings.Cut(pattern, " ")
	if path == "/v1/me/remote" || strings.HasPrefix(path, "/v1/me/remote/") || strings.HasPrefix(path, "/v1/remote/") {
		return
	}
	m.ServeMux.HandleFunc(pattern, handler)
}

// RouteBindingError is BindingError for s. On a route of a person's own
// devices it answers only a session they are served to, so that a query
// that cannot be read tells an account not named nothing.
func (s *Server) RouteBindingError(w http.ResponseWriter, r *http.Request, err error) {
	_, path, _ := strings.Cut(r.Pattern, " ")
	if s.remote != nil && (path == "/v1/me/remote" || strings.HasPrefix(path, "/v1/me/remote/")) {
		if _, refused := s.remoteSession(r); refused != nil {
			writeError(w, refused)
			return
		}
	}
	BindingError(w, r, err)
}

// remoteSession is the person and the session a route of their devices
// acts for: a browser's session, or one of an app, which is bound to a
// key. A CLI's is neither.
func (s *Server) remoteSession(r *http.Request) (signedIn, error) {
	current, err := s.currentSession(r)
	if err != nil {
		return signedIn{}, err
	}
	if !s.remote.opensTo(current.user.GRN) {
		return signedIn{}, errNoRoute
	}
	if current.session.Kind != authn.SessionBrowser && current.session.Key == "" {
		return signedIn{}, errNotRemoteSession
	}
	return current, nil
}

// remoteAs is remoteSession of the one device the path names, which the
// session claimed. The path's ID is compared and never taken in place of
// the claim's.
func (s *Server) remoteAs(r *http.Request, path string) (signedIn, remote.Hash, error) {
	current, id, err := s.remoteClaimed(r)
	if err == nil && id.String() != path {
		err = device.ErrOtherDevice
	}
	return current, id, err
}

// remoteClaimed is remoteSession with the device the session claimed.
func (s *Server) remoteClaimed(r *http.Request) (signedIn, remote.Hash, error) {
	current, err := s.remoteSession(r)
	if err != nil {
		return signedIn{}, remote.Hash{}, err
	}
	id, err := s.remote.service.SessionDevice(r.Context(), current.user.GRN, current.session.ID)
	return current, id, err
}

// remoteRefused answers a refusal of garam's library as the one with
// code that the route states, and every other error as it is. The
// library's own messages name no document.
func remoteRefused(err error, code string) error {
	if errors.Is(err, remote.ErrSequenceLow) || errors.Is(err, remote.ErrSequenceSame) {
		return errorx.NewWithReason(errorx.KindAlreadyExists,
			errorx.Reason{Code: "remote.sequence"}, "a newer key document is held already")
	}
	if held, _, ok := errorx.CodeOf(err); ok && strings.HasPrefix(held, "remote.") {
		return errorx.NewWithReason(errorx.KindInvalidArgument, errorx.Reason{Code: code}, "garam does not take that")
	}
	return err
}

// bytesOf reads text as base64url without padding, in its one form.
func bytesOf(text string) ([]byte, bool) {
	read, err := base64.RawURLEncoding.Strict().DecodeString(text)
	return read, err == nil
}

// hashOf reads the ID of a device, a list or an entry.
func hashOf(text string) (remote.Hash, bool) {
	var hash remote.Hash
	read, ok := bytesOf(text)
	if !ok || len(read) != len(hash) {
		return hash, false
	}
	copy(hash[:], read)
	return hash, true
}

var errRemoteForm = errorx.New(errorx.KindInvalidArgument, "that is not a signed document")

func signedOf(in apigen.RemoteSignedDocument) (remote.Signed, error) {
	document, ok := bytesOf(in.Document)
	signature, signed := bytesOf(in.Signature)
	if !ok || !signed {
		return remote.Signed{}, errRemoteForm
	}
	return remote.Signed{Document: document, Signature: signature}, nil
}

// signedBody reads a signed document from a request.
func signedBody(r *http.Request) (remote.Signed, error) {
	var body apigen.RemoteSignedDocument
	if err := decodeJSON(r, &body); err != nil {
		return remote.Signed{}, err
	}
	return signedOf(body)
}

func signedToAPI(signed remote.Signed) apigen.RemoteSignedDocument {
	return apigen.RemoteSignedDocument{
		Document:  base64.RawURLEncoding.EncodeToString(signed.Document),
		Signature: base64.RawURLEncoding.EncodeToString(signed.Signature),
	}
}

func (s *Server) remoteList(ctx context.Context, owner grn.GRN) (apigen.RemoteList, error) {
	head, err := s.remote.service.Head(ctx, owner)
	if err != nil {
		return apigen.RemoteList{}, err
	}
	return apigen.RemoteList{Id: head.List.String(), Hash: head.Last.String(), Sequence: head.Sequence}, nil
}

// GetMyRemote answers what a device needs before it signs anything.
func (s *Server) GetMyRemote(w http.ResponseWriter, r *http.Request) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.RemoteState{Account: current.user.GRN.String(), Session: current.session.ID, Now: time.Now().UTC()}
	list, err := s.remoteList(r.Context(), current.user.GRN)
	switch {
	case err == nil:
		out.List = &list
	case !errors.Is(err, device.ErrNoList):
		writeError(w, err)
		return
	}
	claimed, ok, err := s.remote.service.ClaimedDevice(r.Context(), current.user.GRN, current.session.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	if ok {
		id := claimed.String()
		out.Device = &id
	}
	writeJSON(w, http.StatusOK, out)
}

// BeginMyRemoteList begins a list with the device that signs its first
// entry, which the caller's session becomes.
func (s *Server) BeginMyRemoteList(w http.ResponseWriter, r *http.Request) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	// A list's first device is an app's.
	if current.session.Key == "" {
		writeError(w, errNotAnApps)
		return
	}
	var body apigen.RemoteListBegin
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	first, err := signedOf(body.Entry)
	if err != nil {
		writeError(w, remoteRefused(remote.ErrForm, "remote.entry"))
		return
	}
	var replaces *remote.Hash
	if body.Replaces != nil {
		// A list takes another's place only soon after a sign-in.
		if time.Since(current.session.SignedInAt) > user.FreshSignIn {
			writeError(w, errorx.NewWithReason(errorx.KindPermissionDenied,
				errorx.Reason{Code: user.ReasonSignInAgain}, "sign in again to begin a new list"))
			return
		}
		last, ok := hashOf(*body.Replaces)
		if !ok {
			writeError(w, device.ErrListMoved)
			return
		}
		replaces = &last
	}
	err = s.remote.service.BeginList(r.Context(), current.user.GRN, first, replaces, current.session.ID)
	if err != nil {
		writeError(w, remoteRefused(err, "remote.entry"))
		return
	}
	list, err := s.remoteList(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, list)
}

// ListMyRemoteEntries answers the entries of the list after a sequence.
func (s *Server) ListMyRemoteEntries(
	w http.ResponseWriter, r *http.Request, list apigen.RemoteListId, params apigen.ListMyRemoteEntriesParams,
) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	id, ok := hashOf(list)
	if !ok {
		writeError(w, device.ErrOtherList)
		return
	}
	page, after, err := countedPage(params.PageSize, params.PageToken, remoteEntriesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	if params.After != nil {
		after = max(after, *params.After)
	}
	entries, err := s.remote.service.Entries(r.Context(), current.user.GRN, id, after, int32(page.Size+1))
	if errors.Is(err, device.ErrNoList) {
		err = device.ErrOtherList
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.RemoteEntryPage{Entries: []apigen.RemoteSignedDocument{}}
	if len(entries) > page.Size {
		entries = entries[:page.Size]
		out.NextPageToken = countToken(after + int64(page.Size))
	}
	for _, entry := range entries {
		out.Entries = append(out.Entries, signedToAPI(entry))
	}
	writeJSON(w, http.StatusOK, out)
}

// countedPage is the page asked of a list that is read by position: its
// token says how many entries came before it.
func countedPage(size *int32, token *string, bound int) (listfilter.Page, int64, error) {
	page, err := listfilter.ParsePage(size, token, bound)
	if err != nil || page.After.ID == "" {
		return page, 0, err
	}
	before, err := strconv.ParseInt(page.After.ID, 10, 64)
	if err != nil || before < 0 {
		return page, 0, listfilter.ErrToken
	}
	return page, before, nil
}

func countToken(before int64) *string {
	token := listfilter.Cursor{ID: strconv.FormatInt(before, 10)}.Token()
	return &token
}

// AppendMyRemoteEntry adds a signed entry to the list. One that removes
// a device ends its session with it.
func (s *Server) AppendMyRemoteEntry(w http.ResponseWriter, r *http.Request, list apigen.RemoteListId) {
	current, err := s.remoteSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	id, ok := hashOf(list)
	if !ok {
		writeError(w, device.ErrOtherList)
		return
	}
	entry, err := signedBody(r)
	if err != nil {
		writeError(w, remoteRefused(err, "remote.entry"))
		return
	}
	err = s.remote.service.Append(r.Context(), current.user.GRN, id, entry)
	switch {
	case errors.Is(err, remote.ErrPrevious):
		// The last entry sent again, as after a lost answer, is
		// answered as before.
		last, readErr := s.remote.service.IsLast(r.Context(), current.user.GRN, id, entry)
		switch {
		case readErr != nil:
			err = readErr
		case last:
			err = nil
		default:
			err = device.ErrListMoved
		}
	case errors.Is(err, device.ErrNoList):
		err = device.ErrOtherList
	}
	if err != nil {
		writeError(w, remoteRefused(err, "remote.entry"))
		return
	}
	// The session that removed its own device is over by now, and was
	// read before.
	head, err := s.remoteList(r.Context(), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, head)
}
