package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

func remoteOn(p *pgxpool.Pool, srv *api.Server) {
	srv.WithRemoteDevices(device.NewService(devicepg.New(p), time.Now), api.RemoteStreams{})
}

func remoteRoutes(id string) []string {
	return []string{
		"GET /v1/me/remote", "POST /v1/me/remote/lists",
		"GET /v1/me/remote/lists/" + id + "/entries", "POST /v1/me/remote/lists/" + id + "/entries",
		"GET /v1/me/remote/devices", "PUT /v1/me/remote/devices/" + id + "/key-document",
		"PUT /v1/me/remote/devices/" + id + "/session", "PUT /v1/me/remote/devices/" + id + "/leaving",
		"POST /v1/me/remote/devices/" + id + "/taken", "GET /v1/me/remote/devices/" + id + "/stream",
		"POST /v1/me/remote/envelopes",
		"PUT /v1/me/remote/devices/" + id + "/push-token", "DELETE /v1/me/remote/devices/" + id + "/push-token",
		"POST /v1/me/remote/approvals", "GET /v1/me/remote/approvals",
		"DELETE /v1/me/remote/approvals/" + id, "PUT /v1/me/remote/approvals/" + id + "/parts/proof",
		"POST /v1/me/remote/devices/" + id + "/reader-token", "GET /v1/remote/waiting",
		"POST /v1/remote/leavings",
		"GET /v1/me/remote/requests/stream", "GET /v1/me/remote/requests/pcs",
		"POST /v1/me/remote/asks", "POST /v1/me/remote/asks/" + id + "/answer",
	}
}

// person is one signed-in session of a person against the routes.
type person struct {
	t       *testing.T
	s       *deviceStack
	present func(*http.Request)
}

// do sends body as JSON, reads the answer into out where the status is
// want, and answers the answer's text.
func (p person) do(want int, method, path string, body, out any) string {
	p.t.Helper()
	var sent []byte
	if body != nil {
		var err error
		sent, err = json.Marshal(body)
		require.NoError(p.t, err)
	}
	status, got := p.s.call(p.t, method, path, bytes.NewReader(sent), "application/json", p.present)
	require.Equal(p.t, want, status, "%s %s: %s", method, path, got)
	if out != nil {
		require.NoError(p.t, json.Unmarshal([]byte(got), out), got)
	}
	return got
}

func (p person) session() string {
	p.t.Helper()
	var state apigen.RemoteState
	p.do(http.StatusOK, "GET", "/v1/me/remote", nil, &state)
	return state.Session
}

func (p person) claim(d remoteDevice) {
	p.t.Helper()
	// No route takes a browser's claim (ADR-0468): one is kept as a
	// release before did.
	if d.object.Kind == remote.KindBrowser {
		session := p.session()
		_, err := device.NewService(devicepg.New(p.s.pool), time.Now).
			Claim(p.t.Context(), d.owner, session, d.claim(p.t, session))
		require.NoError(p.t, err)
		return
	}
	p.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+d.object.ID().String()+"/session",
		wireDocument(d.claim(p.t, p.session())), nil)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func wireDocument(s remote.Signed) apigen.RemoteSignedDocument {
	return apigen.RemoteSignedDocument{Document: b64(s.Document), Signature: b64(s.Signature)}
}

func wireEnvelope(e remote.Envelope) apigen.RemoteEnvelopeSend {
	return apigen.RemoteEnvelopeSend{Envelope: apigen.RemoteEnvelope{
		Head: b64(e.Head), Signature: b64(e.Signature), Ciphertext: b64(e.Ciphertext)}}
}

// app is a session of an app of ada's, signed in just now: the person
// who presents its access token, and that token.
func (s *deviceStack) app(t *testing.T) (person, string) {
	t.Helper()
	return s.appOf(t, s.adaGRN)
}

// appOf is app for a session of who's.
func (s *deviceStack) appOf(t *testing.T, who grn.GRN) (person, string) {
	t.Helper()
	token := "app-" + uuid.NewString()
	_, err := s.pool.Exec(t.Context(), `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at, kind, name,
			refresh_hash, refresh_expires_at, cnf_jkt, last_used_at, authenticated_at)
		VALUES (encode(sha256($1::bytea), 'hex'), $2, now(), now() + interval '1 day', 'cli', 'desktop',
			encode(sha256(('refresh ' || $1)::bytea), 'hex'), now() + interval '30 days', repeat('k', 43), now(), now())`,
		token, who.String())
	require.NoError(t, err)
	return person{t: t, s: s, present: sessionBearer(token)}, token
}

// another is a second browser session of ada's.
func (s *deviceStack) another(t *testing.T) person {
	t.Helper()
	token := "another-" + time.Now().Format("150405.000000000")
	_, err := s.pool.Exec(t.Context(), `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at)
		VALUES (encode(sha256($1::bytea), 'hex'), $2, now(), now() + interval '1 day')`, token, s.adaGRN.String())
	require.NoError(t, err)
	cookie := *s.ada
	cookie.Value = token
	return person{t: t, s: s, present: sessionCookie(&cookie)}
}

// remoteStack is a stack with a list of a PC, which an app's session of
// ada's claimed, and a browser, which a browser's session of hers did.
type remoteStack struct {
	s           *deviceStack
	pc, browser remoteDevice
	list        *remote.List
	atPC, atWeb person
	eve         person
}

func (r remoteStack) entries() string {
	return "/v1/me/remote/lists/" + r.list.ID().String() + "/entries"
}

func newRemoteStack(t *testing.T) remoteStack {
	t.Helper()
	return newRemoteStackWith(t, remoteOn)
}

func newRemoteStackWith(t *testing.T, served func(*pgxpool.Pool, *api.Server)) remoteStack {
	t.Helper()
	s := newDeviceStack(t, served)
	r := remoteStack{s: s,
		pc:      newRemoteDevice(t, s.adaGRN, remote.KindPC, remote.RoleBoth),
		browser: newRemoteDevice(t, s.adaGRN, remote.KindBrowser, remote.RoleViewer),
		eve:     person{t: t, s: s, present: sessionCookie(s.eve)},
	}
	r.browser.object.ApprovalKey = nil
	r.atPC, _ = s.app(t)
	r.atWeb = s.another(t)
	list, first := beganBy(t, r.pc)
	r.list = list
	var head apigen.RemoteList
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/lists",
		apigen.RemoteListBegin{Entry: wireDocument(first)}, &head)
	assert.Equal(t, list.ID().String(), head.Id)
	keepBrowser(t, s.pool, list, addedBy(t, list, r.pc, r.browser), r.browser)
	r.atWeb.claim(r.browser)
	return r
}

func TestDeviceRoutes_OffTheyAreNoRoutes(t *testing.T) {
	s := newDeviceStack(t)
	ada := person{t: t, s: s, present: sessionCookie(s.ada)}
	missing := func(method string) (int, string) {
		return s.call(t, method, "/v1/nothing-here", strings.NewReader("{"), "application/json", ada.present)
	}
	for _, route := range remoteRoutes("x") {
		method, path, _ := strings.Cut(route, " ")
		wantStatus, wantBody := missing(method)
		status, body := s.call(t, method, path+"?pageSize=no", strings.NewReader("{"), "application/json", ada.present)
		assert.Equal(t, http.StatusNotFound, status, route)
		assert.Equal(t, wantStatus, status, route)
		assert.Equal(t, wantBody, body, route)
	}
}

func TestDeviceRoutes_ACLIsSessionReachesNoneAndAnAppsDoes(t *testing.T) {
	s := newDeviceStack(t, remoteOn)
	tokens := s.approvedTokens(t)
	app := person{t: t, s: s, present: sessionBearer(tokens.AccessToken)}
	app.do(http.StatusForbidden, "GET", "/v1/me/remote", nil, nil)
	app.do(http.StatusForbidden, "GET", "/v1/me/remote/devices", nil, nil)
	app.do(http.StatusForbidden, "GET", "/v1/me/remote/approvals", nil, nil)
	// An app's session is bound to a key.
	execSQL(t, s.pool, `UPDATE sessions SET cnf_jkt = repeat('k', 43), last_used_at = now() WHERE kind = 'cli'`)
	app.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
}

func TestDeviceRoutes_ADevicesWordIsItsOwnSessions(t *testing.T) {
	r := newRemoteStack(t)
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	pc, browser := r.pc.object.ID().String(), r.browser.object.ID().String()
	devices := "/v1/me/remote/devices/"
	none := r.s.another(t)

	got := r.atWeb.do(http.StatusForbidden, "PUT", devices+pc+"/key-document", wireDocument(r.pc.keys(t, 2)), nil)
	assert.Contains(t, got, "remote.other_device")
	none.do(http.StatusForbidden, "PUT", devices+pc+"/key-document", wireDocument(r.pc.keys(t, 2)), nil)
	r.atPC.do(http.StatusNoContent, "PUT", devices+pc+"/key-document", wireDocument(r.pc.keys(t, 3)), nil)
	got = r.atPC.do(http.StatusConflict, "PUT", devices+pc+"/key-document", wireDocument(r.pc.keys(t, 2)), nil)
	assert.Contains(t, got, "remote.sequence")
	got = r.atPC.do(http.StatusBadRequest, "PUT", devices+pc+"/session",
		wireDocument(r.browser.claim(t, r.atPC.session())), nil)
	assert.Contains(t, got, "remote.claim")
	// A session that is one device's claims no other, which its app
	// answers by signing in again.
	got = r.atPC.do(http.StatusForbidden, "PUT", devices+browser+"/session",
		wireDocument(r.browser.claim(t, r.atPC.session())), nil)
	assert.Contains(t, got, "remote.other_device")
	forged := r.pc.claim(t, r.atPC.session())
	forged.Signature = r.browser.claim(t, r.atPC.session()).Signature
	got = r.atPC.do(http.StatusBadRequest, "PUT", devices+pc+"/session", wireDocument(forged), nil)
	assert.Contains(t, got, "remote.claim")

	w := talk{ada: r.s.adaGRN, list: r.list}
	sealed := w.seal(t, r.pc, r.browser, remote.ClassLive, 1)
	send := wireEnvelope(sealed)
	// Only the sender's own session sends it.
	got = r.atWeb.do(http.StatusBadRequest, "POST", "/v1/me/remote/envelopes", send, nil)
	assert.Contains(t, got, "remote.envelope")
	for _, secret := range []string{send.Envelope.Head, send.Envelope.Ciphertext} {
		assert.NotContains(t, got, secret)
	}
	none.do(http.StatusForbidden, "POST", "/v1/me/remote/envelopes", send, nil)
	var state apigen.RemoteEnvelopeState
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes", send, &state)
	assert.Equal(t, apigen.RemoteEnvelopeStateStateWaiting, state.State)

	took := apigen.RemoteTaken{Envelopes: []apigen.RemoteEnvelopeName{{
		From: pc, Class: apigen.RemoteEnvelopeNameClass(remote.ClassLive), Number: 1,
		CiphertextHash: taken(r.pc, remote.ClassLive, 1, sealed).CiphertextHash.String()}}}
	held := `SELECT count(*) FROM remote_envelopes`
	r.atPC.do(http.StatusForbidden, "POST", devices+browser+"/taken", took, nil)
	assert.Equal(t, 1, countRows(t, r.s.pool, held))
	r.atWeb.do(http.StatusNoContent, "POST", devices+browser+"/taken", took, nil)
	assert.Zero(t, countRows(t, r.s.pool, held))
	for _, secret := range []string{send.Envelope.Head, send.Envelope.Ciphertext, "A device"} {
		assert.NotContains(t, logged.String(), secret)
	}
}

func TestDeviceRoutes_AnotherPersonReadsAndCountsNothing(t *testing.T) {
	r := newRemoteStack(t)
	var state apigen.RemoteState
	r.eve.do(http.StatusOK, "GET", "/v1/me/remote", nil, &state)
	assert.Nil(t, state.List)
	got := r.eve.do(http.StatusNotFound, "GET", r.entries(), nil, nil)
	assert.Contains(t, got, "remote.other_list")
	var page apigen.RemoteDevicePage
	r.eve.do(http.StatusOK, "GET", "/v1/me/remote/devices", nil, &page)
	assert.Empty(t, page.Devices)
	pc := r.pc.object.ID().String()
	r.eve.do(http.StatusForbidden, "PUT", "/v1/me/remote/devices/"+pc+"/key-document",
		wireDocument(r.pc.keys(t, 2)), nil)
	eveApp, _ := r.s.appOf(t, r.s.eveGRN)
	got = eveApp.do(http.StatusNotFound, "PUT", "/v1/me/remote/devices/"+pc+"/session",
		wireDocument(r.pc.claim(t, eveApp.session())), nil)
	assert.Contains(t, got, "remote.unlisted")
	r.eve.do(http.StatusNotFound, "GET", "/v1/me/remote/approvals", nil, nil)
}

func TestDeviceRoutes_ListsAndDevicesAreReadInPages(t *testing.T) {
	r := newRemoteStack(t)
	var first, second apigen.RemoteEntryPage
	r.atPC.do(http.StatusOK, "GET", r.entries()+"?pageSize=1", nil, &first)
	require.Len(t, first.Entries, 1)
	require.NotNil(t, first.NextPageToken)
	r.atPC.do(http.StatusOK, "GET", r.entries()+"?pageSize=1&pageToken="+*first.NextPageToken, nil, &second)
	require.Len(t, second.Entries, 1)
	assert.Nil(t, second.NextPageToken)
	assert.NotEqual(t, first.Entries[0], second.Entries[0])
	var after apigen.RemoteEntryPage
	r.atPC.do(http.StatusOK, "GET", r.entries()+"?after=1", nil, &after)
	assert.Equal(t, second.Entries, after.Entries)

	var one, two apigen.RemoteDevicePage
	r.atPC.do(http.StatusOK, "GET", "/v1/me/remote/devices?pageSize=1", nil, &one)
	require.Len(t, one.Devices, 1)
	require.NotNil(t, one.NextPageToken)
	r.atPC.do(http.StatusOK, "GET", "/v1/me/remote/devices?pageSize=1&pageToken="+*one.NextPageToken, nil, &two)
	require.Len(t, two.Devices, 1)
	assert.Nil(t, two.NextPageToken)
	assert.Equal(t, r.pc.object.ID().String(), one.Devices[0].Device)
	assert.Equal(t, r.browser.object.ID().String(), two.Devices[0].Device)
	assert.False(t, two.Devices[0].Connected)
}

func TestDeviceRoutes_TheLastEntrySentAgainIsAnsweredAsBefore(t *testing.T) {
	r := newRemoteStack(t)
	entries := r.list.Entries()
	var head apigen.RemoteList
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(entries[len(entries)-1]), &head)
	assert.EqualValues(t, 2, head.Sequence)
	got := r.atPC.do(http.StatusConflict, "POST", r.entries(), wireDocument(entries[0]), nil)
	assert.Contains(t, got, "remote.list_moved")
}

func TestDeviceRoutes_ARemovalEndsTheDevicesSession(t *testing.T) {
	r := newRemoteStack(t)
	removes, err := r.list.SignRemove(r.browser.object.ID(), 1_800_000_000_002, r.pc.object.ID(), r.pc.approval)
	require.NoError(t, err)
	r.atWeb.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(removes), nil)
	r.atWeb.do(http.StatusUnauthorized, "GET", "/v1/me/remote", nil, nil)
	r.atPC.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
}

func TestDeviceRoutes_AListTakesAnothersPlaceOnlySoonAfterASignIn(t *testing.T) {
	r := newRemoteStack(t)
	next := newRemoteDevice(t, r.s.adaGRN, remote.KindPC, remote.RoleBoth)
	_, first := beganBy(t, next)
	got := r.atPC.do(http.StatusConflict, "POST", "/v1/me/remote/lists",
		apigen.RemoteListBegin{Entry: wireDocument(first)}, nil)
	assert.Contains(t, got, "remote.list_moved")
	last, _ := r.list.Newest()
	replaces := last.String()
	begin := apigen.RemoteListBegin{Entry: wireDocument(first), Replaces: &replaces}
	// An app's sign-in is as old as its person's, however new its session.
	execSQL(t, r.s.pool, `UPDATE sessions SET authenticated_at = now() - interval '11 minutes'`)
	got = r.atPC.do(http.StatusForbidden, "POST", "/v1/me/remote/lists", begin, nil)
	assert.Contains(t, got, "sign_in_again")
	execSQL(t, r.s.pool, `UPDATE sessions SET authenticated_at = NULL`)
	got = r.atPC.do(http.StatusForbidden, "POST", "/v1/me/remote/lists", begin, nil)
	assert.Contains(t, got, "sign_in_again")
	execSQL(t, r.s.pool, `UPDATE sessions SET authenticated_at = now() - interval '9 minutes'`)
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/lists", begin, nil)
}

func TestDeviceRoutes_AnApprovalIsBegunByADeviceThatSigns(t *testing.T) {
	r := newRemoteStack(t)
	id := b64(bytes.Repeat([]byte{4}, 16))
	begin := apigen.RemoteApprovalBegin{Approval: id, Way: apigen.RemoteApprovalBeginWay(remote.WayNumbers)}
	approvals := "/v1/me/remote/approvals"
	r.atWeb.do(http.StatusForbidden, "POST", approvals, begin, nil)
	r.s.another(t).do(http.StatusForbidden, "POST", approvals, begin, nil)
	r.atPC.do(http.StatusCreated, "POST", approvals, begin, nil)
	value := b64(bytes.Repeat([]byte{1}, 32))
	var held apigen.RemoteApproval
	r.atWeb.do(http.StatusOK, "PUT", approvals+"/"+id+"/parts/commitment",
		apigen.RemoteApprovalPart{Value: &value}, &held)
	r.atPC.do(http.StatusOK, "GET", approvals, nil, &held)
	require.NotNil(t, held.Commitment)
	assert.Equal(t, value, *held.Commitment)
	r.atPC.do(http.StatusNoContent, "DELETE", approvals+"/"+id, nil, nil)
	r.atPC.do(http.StatusNotFound, "GET", approvals, nil, nil)
}

func TestDeviceRoutes_ABrowsersLeavingIsGivenOutWhenItSignsOut(t *testing.T) {
	r := newRemoteStack(t)
	added, _ := r.list.Newest()
	leaving := wireDocument(r.browser.leaving(t, added))
	path := "/v1/me/remote/devices/" + r.browser.object.ID().String() + "/leaving"
	r.atPC.do(http.StatusForbidden, "PUT", path, leaving, nil)
	r.atWeb.do(http.StatusNoContent, "PUT", path, leaving, nil)
	leftOnes := func() int {
		var page apigen.RemoteDevicePage
		r.atPC.do(http.StatusOK, "GET", "/v1/me/remote/devices", nil, &page)
		n := 0
		for _, d := range page.Devices {
			if d.Leaving != nil {
				n++
			}
		}
		return n
	}
	assert.Zero(t, leftOnes(), "the browser is signed in")
	w := talk{ada: r.s.adaGRN, list: r.list}
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes",
		wireEnvelope(w.seal(t, r.pc, r.browser, remote.ClassLive, 1)), nil)
	cookie := &http.Request{Header: http.Header{}}
	r.atWeb.present(cookie)
	web, err := cookie.Cookie("garam_session")
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(r.s.pool).Delete(t.Context(), web.Value))
	assert.Equal(t, 1, leftOnes())
	assert.Zero(t, countRows(t, r.s.pool, `SELECT count(*) FROM remote_envelopes`), "what waited for the browser")
}

func TestDeviceRoutes_AnExpiredSessionsPruningSignsNothingOut(t *testing.T) {
	r := newRemoteStack(t)
	added, _ := r.list.Newest()
	r.atWeb.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/leaving",
		wireDocument(r.browser.leaving(t, added)), nil)
	var released apigen.RemoteDevicePage
	execSQL(t, r.s.pool, `UPDATE sessions SET expires_at = now() - interval '1 second'
		WHERE id IN (SELECT session_id FROM remote_devices)`)
	execSQL(t, r.s.pool, `DELETE FROM sessions WHERE expires_at <= now()`)
	r.eve.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
	r.s.another(t).do(http.StatusOK, "GET", "/v1/me/remote/devices", nil, &released)
	for _, d := range released.Devices {
		assert.Nil(t, d.Leaving)
	}
}

func TestDeviceRoutes_ALeavingTakesABrowserOutWithoutASessionAFewTimesAMinute(t *testing.T) {
	r := newRemoteStack(t)
	added, _ := r.list.Newest()
	nobody := person{t: t, s: r.s}
	nobody.do(http.StatusNoContent, "POST", "/v1/remote/leavings",
		wireDocument(r.browser.leaving(t, added)), nil)
	r.atWeb.do(http.StatusUnauthorized, "GET", "/v1/me/remote", nil, nil)
	for range api.LeavingsAMinute - 1 {
		nobody.do(http.StatusNoContent, "POST", "/v1/remote/leavings",
			apigen.RemoteSignedDocument{Document: "no", Signature: "no"}, nil)
	}
	nobody.do(http.StatusTooManyRequests, "POST", "/v1/remote/leavings",
		apigen.RemoteSignedDocument{Document: "no", Signature: "no"}, nil)
}

func TestDeviceRoutes_ABrowsersSessionIsNoAppsDevice(t *testing.T) {
	r := newRemoteStack(t)
	web := r.s.another(t)
	next := newRemoteDevice(t, r.s.adaGRN, remote.KindPC, remote.RoleBoth)
	_, first := beganBy(t, next)
	last, _ := r.list.Newest()
	replaces := last.String()
	got := web.do(http.StatusForbidden, "POST", "/v1/me/remote/lists",
		apigen.RemoteListBegin{Entry: wireDocument(first), Replaces: &replaces}, nil)
	assert.Contains(t, got, "only an app")
	got = web.do(http.StatusForbidden, "PUT", "/v1/me/remote/devices/"+r.pc.object.ID().String()+"/session",
		wireDocument(r.pc.claim(t, web.session())), nil)
	assert.Contains(t, got, "only an app")
	// A listed browser's claim is not taken either (ADR-0468).
	got = web.do(http.StatusForbidden, "PUT", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/session",
		wireDocument(r.browser.claim(t, web.session())), nil)
	assert.Contains(t, got, "only an app")
}

func TestDeviceRoutes_ARemovalEndsEverySessionThatClaimedTheDevice(t *testing.T) {
	r := newRemoteStack(t)
	// A web client's session, which the sign-in opened.
	parent := r.s.another(t)
	opened := r.s.another(t)
	execSQL(t, r.s.pool, `UPDATE sessions SET signed_in_from = (
			SELECT id FROM sessions ORDER BY created_at DESC OFFSET 1 LIMIT 1)
		WHERE id = (SELECT id FROM sessions ORDER BY created_at DESC LIMIT 1)`)
	newer := r.s.another(t)
	opened.claim(r.browser)
	newer.claim(r.browser)
	removes, err := r.list.SignRemove(r.browser.object.ID(), 1_800_000_000_002, r.pc.object.ID(), r.pc.approval)
	require.NoError(t, err)
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(removes), nil)
	for name, session := range map[string]person{
		"the first": r.atWeb, "a web client's": opened, "the sign-in that opened it": parent, "the newest": newer} {
		status, body := r.s.call(t, "GET", "/v1/me/remote", nil, "", session.present)
		assert.Equal(t, http.StatusUnauthorized, status, "%s: %s", name, body)
	}
}

func TestDeviceRoutes_APCsSignOutKeepsWhatWaitsForIt(t *testing.T) {
	r := newRemoteStack(t)
	w := talk{ada: r.s.adaGRN, list: r.list}
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes",
		wireEnvelope(w.seal(t, r.pc, r.browser, remote.ClassLive, 1)), nil)
	execSQL(t, r.s.pool, `DELETE FROM sessions WHERE kind = 'cli'`)
	assert.Equal(t, 1, countRows(t, r.s.pool, `SELECT count(*) FROM remote_envelopes`))
}

func TestDeviceRoutes_ASessionThatCanStillRefreshIsSignedOut(t *testing.T) {
	r := newRemoteStack(t)
	added, _ := r.list.Newest()
	r.atWeb.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/leaving",
		wireDocument(r.browser.leaving(t, added)), nil)
	execSQL(t, r.s.pool, `UPDATE sessions SET expires_at = now() - interval '1 second',
			kind = 'cli', name = 'web', cnf_jkt = repeat('k', 43), last_used_at = now(),
			refresh_hash = 'spent-not', refresh_expires_at = now() + interval '1 day'
		WHERE id IN (SELECT session_id FROM remote_devices WHERE kind = 'browser')`)
	execSQL(t, r.s.pool, `DELETE FROM sessions WHERE expires_at <= now()`)
	assert.Equal(t, 1, countRows(t, r.s.pool, `SELECT count(*) FROM remote_leavings WHERE released_at IS NOT NULL`))
}

// What a session says is taken only while it is still the device's when
// the write is made.
func TestDeviceRoutes_ASessionThatEndedMeanwhileSaysNothing(t *testing.T) {
	r := newRemoteStack(t)
	ctx := t.Context()
	store := devicepg.New(r.s.pool)
	service := device.NewService(store, time.Now)
	var session string
	require.NoError(t, r.s.pool.QueryRow(ctx,
		`SELECT session_id::text FROM remote_devices WHERE kind = 'browser'`).Scan(&session))
	added, _ := r.list.Newest()
	leaving := r.browser.leaving(t, added)
	w := talk{ada: r.s.adaGRN, list: r.list}
	id := r.browser.object.ID()
	sealed := w.seal(t, r.browser, r.pc, remote.ClassLive, 1)
	assert.ErrorIs(t, service.Send(ctx, r.s.adaGRN, session, r.pc.object.ID(),
		w.seal(t, r.pc, r.browser, remote.ClassLive, 1), false), device.ErrOtherDevice, "another device's session")

	execSQL(t, r.s.pool, `DELETE FROM sessions WHERE id = $1`, session)
	assert.ErrorIs(t, service.Send(ctx, r.s.adaGRN, session, id, sealed, false), device.ErrOtherDevice)
	assert.ErrorIs(t, service.KeepLeaving(ctx, r.s.adaGRN, session, id, leaving), device.ErrOtherDevice)
	assert.Zero(t, countRows(t, r.s.pool, `SELECT count(*) FROM remote_envelopes`))
	assert.Zero(t, countRows(t, r.s.pool, `SELECT count(*) FROM remote_leavings`))
}

func TestDeviceRoutes_ABrowserThatLeftIsNoSessionsDevice(t *testing.T) {
	r := newRemoteStack(t)
	added, _ := r.list.Newest()
	r.atWeb.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/leaving",
		wireDocument(r.browser.leaving(t, added)), nil)
	execSQL(t, r.s.pool, `UPDATE remote_leavings SET released_at = now()`)
	got := r.atWeb.do(http.StatusForbidden, "POST", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/taken",
		apigen.RemoteTaken{Envelopes: []apigen.RemoteEnvelopeName{}}, nil)
	assert.Contains(t, got, "remote.other_device")
}

func TestDeviceRoutes_OneRequestNamesAtMost200Envelopes(t *testing.T) {
	r := newRemoteStack(t)
	path := "/v1/me/remote/devices/" + r.pc.object.ID().String() + "/taken"
	named := make([]apigen.RemoteEnvelopeName, 200)
	for i := range named {
		named[i] = apigen.RemoteEnvelopeName{From: r.browser.object.ID().String(), Number: int64(i + 1),
			Class: apigen.RemoteEnvelopeNameClass(remote.ClassLive), CiphertextHash: r.pc.object.ID().String()}
	}
	r.atPC.do(http.StatusNoContent, "POST", path, apigen.RemoteTaken{Envelopes: named}, nil)
	r.atPC.do(http.StatusBadRequest, "POST", path, apigen.RemoteTaken{Envelopes: append(named, named[0])}, nil)
}

// A sign-out that postgres ends to break a deadlock is run again.
func TestDeviceRoutes_ASignOutIsRunAgainAfterADeadlock(t *testing.T) {
	r := newRemoteStack(t)
	ctx := t.Context()
	added, _ := r.list.Newest()
	r.atWeb.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/leaving",
		wireDocument(r.browser.leaving(t, added)), nil)
	cookie := &http.Request{Header: http.Header{}}
	r.atWeb.present(cookie)
	web, err := cookie.Cookie("garam_session")
	require.NoError(t, err)

	// Another write holds the leaving and then wants the session, which
	// the sign-out holds while it wants the leaving.
	other, err := r.s.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = other.Rollback(context.WithoutCancel(ctx)) }()
	_, err = other.Exec(ctx, `SELECT 1 FROM remote_leavings FOR UPDATE`)
	require.NoError(t, err)
	signedOut := make(chan error, 1)
	go func() { signedOut <- authnpg.NewSessionStore(r.s.pool).Delete(ctx, web.Value) }()
	require.Eventually(t, func() bool {
		return countRows(t, r.s.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%DeleteSession %'`) == 1
	}, 5*time.Second, 10*time.Millisecond)
	_, err = other.Exec(ctx, `SELECT 1 FROM sessions WHERE token_hash = encode(sha256($1::bytea), 'hex') FOR UPDATE`,
		web.Value)
	require.NoError(t, err)
	require.NoError(t, other.Commit(ctx))
	require.NoError(t, <-signedOut)
	assert.Equal(t, 1, countRows(t, r.s.pool, `SELECT count(*) FROM remote_leavings WHERE released_at IS NOT NULL`))
}

// A page that holds no keys asks what its session claimed, to say that it
// signs out before it is approved again.
func TestDeviceRoutes_ASessionIsToldTheDeviceItClaimedAndNoOthers(t *testing.T) {
	r := newRemoteStack(t)
	claimed := func(p person) *string {
		var state apigen.RemoteState
		p.do(http.StatusOK, "GET", "/v1/me/remote", nil, &state)
		return state.Device
	}
	browser := r.browser.object.ID().String()
	require.NotNil(t, claimed(r.atWeb))
	assert.Equal(t, browser, *claimed(r.atWeb))
	require.NotNil(t, claimed(r.atPC))
	assert.Equal(t, r.pc.object.ID().String(), *claimed(r.atPC))
	assert.Nil(t, claimed(r.s.another(t)))
	assert.Nil(t, claimed(r.eve))

	// A device that left holds its session to it still.
	added, _ := r.list.Newest()
	r.atWeb.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+browser+"/leaving",
		wireDocument(r.browser.leaving(t, added)), nil)
	execSQL(t, r.s.pool, `UPDATE remote_leavings SET released_at = now()`)
	require.NotNil(t, claimed(r.atWeb))
	assert.Equal(t, browser, *claimed(r.atWeb))
}

func TestDeviceRoutes_AnApprovalSaysTheKindItAdds(t *testing.T) {
	r := newRemoteStack(t)
	approvals := "/v1/me/remote/approvals"
	begin := func(id byte, adds *apigen.RemoteApprovalBeginAdds) apigen.RemoteApprovalBegin {
		return apigen.RemoteApprovalBegin{Approval: b64(bytes.Repeat([]byte{id}, 16)),
			Way: apigen.RemoteApprovalBeginWay(remote.WayQR), Adds: adds}
	}
	pc, phone := apigen.RemoteApprovalBeginAddsPc, apigen.RemoteApprovalBeginAddsPhone
	var held apigen.RemoteApproval
	r.atPC.do(http.StatusCreated, "POST", approvals, begin(1, &pc), &held)
	require.NotNil(t, held.Adds)
	assert.Equal(t, apigen.RemoteApprovalAddsPc, *held.Adds)
	r.atWeb.do(http.StatusOK, "GET", approvals, nil, &held)
	require.NotNil(t, held.Adds)
	assert.Equal(t, apigen.RemoteApprovalAddsPc, *held.Adds)

	// Begun again it is the same one, and for another kind it is refused.
	r.atPC.do(http.StatusCreated, "POST", approvals, begin(1, &pc), nil)
	got := r.atPC.do(http.StatusConflict, "POST", approvals, begin(1, &phone), nil)
	assert.Contains(t, got, "remote.part_given")
	r.atPC.do(http.StatusConflict, "POST", approvals, begin(1, nil), nil)

	// The next one keeps nothing of the last.
	held = apigen.RemoteApproval{}
	r.atPC.do(http.StatusCreated, "POST", approvals, begin(2, nil), &held)
	assert.Nil(t, held.Adds)
	for _, other := range []apigen.RemoteApprovalBeginAdds{"", "watch"} {
		r.atPC.do(http.StatusBadRequest, "POST", approvals, begin(3, &other), nil)
	}
	browser := apigen.RemoteApprovalBeginAddsBrowser
	got = r.atPC.do(http.StatusBadRequest, "POST", approvals, begin(3, &browser), nil)
	assert.Contains(t, got, "remote.browser")
	held = apigen.RemoteApproval{}
	r.atPC.do(http.StatusOK, "GET", approvals, nil, &held)
	assert.Equal(t, b64(bytes.Repeat([]byte{2}, 16)), held.Approval)
}

// A process of the build before adds begins approvals against the schema
// while both run. It leaves the column as it was.
func TestDeviceRoutes_ABuildThatSaysNoKindStillBeginsApprovals(t *testing.T) {
	r := newRemoteStack(t)
	pc := apigen.RemoteApprovalBeginAddsPc
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/approvals", apigen.RemoteApprovalBegin{
		Approval: b64(bytes.Repeat([]byte{1}, 16)),
		Way:      apigen.RemoteApprovalBeginWay(remote.WayQR), Adds: &pc}, nil)
	execSQL(t, r.s.pool, `INSERT INTO remote_approvals (owner_grn, approval_id, way, expires_at)
			VALUES ($1, $2, $3, now() + interval '2 minutes')
			ON CONFLICT (owner_grn) DO UPDATE SET approval_id = excluded.approval_id, way = excluded.way,
				expires_at = excluded.expires_at, listed_offer = NULL, listed_signature = NULL,
				new_commitment = NULL, new_offer = NULL, new_signature = NULL, proof = NULL
			WHERE remote_approvals.approval_id <> excluded.approval_id OR remote_approvals.expires_at <= now()`,
		r.s.adaGRN.String(), bytes.Repeat([]byte{2}, 16), "numbers")
	var held apigen.RemoteApproval
	r.atWeb.do(http.StatusOK, "GET", "/v1/me/remote/approvals", nil, &held)
	assert.Equal(t, b64(bytes.Repeat([]byte{2}, 16)), held.Approval)
	// The kind of the approval before stays: the signed offer is what a
	// page goes by.
	require.NotNil(t, held.Adds)
	assert.Equal(t, apigen.RemoteApprovalAddsPc, *held.Adds)
}
