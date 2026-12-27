package integration_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/remote"
)

func remoteOn(p *pgxpool.Pool, srv *api.Server) {
	srv.WithRemoteDevices(device.NewService(devicepg.New(p), time.Now), operator.NewLimiter(
		operator.LimiterConfig{Limit: api.LeavingsAMinute, Window: time.Minute, MaxKeys: 10}))
}

func remoteRoutes(id string) []string {
	return []string{
		"GET /v1/me/remote", "POST /v1/me/remote/lists",
		"GET /v1/me/remote/lists/" + id + "/entries", "POST /v1/me/remote/lists/" + id + "/entries",
		"GET /v1/me/remote/devices", "PUT /v1/me/remote/devices/" + id + "/key-document",
		"PUT /v1/me/remote/devices/" + id + "/session", "PUT /v1/me/remote/devices/" + id + "/leaving",
		"POST /v1/me/remote/devices/" + id + "/taken", "GET /v1/me/remote/devices/" + id + "/stream",
		"POST /v1/me/remote/envelopes", "POST /v1/me/remote/approvals", "GET /v1/me/remote/approvals",
		"DELETE /v1/me/remote/approvals/" + id, "PUT /v1/me/remote/approvals/" + id + "/parts/proof",
		"POST /v1/remote/leavings",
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

// remoteStack is a stack with a list of a PC, which ada's browser
// session claimed, and a browser, which another session of hers did.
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
	s := newDeviceStack(t, remoteOn)
	r := remoteStack{s: s,
		pc:      newRemoteDevice(t, s.adaGRN, remote.KindPC, remote.RoleBoth),
		browser: newRemoteDevice(t, s.adaGRN, remote.KindBrowser, remote.RoleViewer),
		atPC:    person{t: t, s: s, present: sessionCookie(s.ada)},
		eve:     person{t: t, s: s, present: sessionCookie(s.eve)},
	}
	r.browser.object.ApprovalKey = nil
	r.atWeb = s.another(t)
	list, first := beganBy(t, r.pc)
	r.list = list
	var head apigen.RemoteList
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/lists",
		apigen.RemoteListBegin{Entry: wireDocument(first)}, &head)
	assert.Equal(t, list.ID().String(), head.Id)
	adds := addedBy(t, list, r.pc, r.browser)
	r.atPC.do(http.StatusOK, "POST", r.entries(), wireDocument(adds), &head)
	require.NoError(t, list.Take(adds))
	assert.EqualValues(t, 2, head.Sequence)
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
	got = r.eve.do(http.StatusNotFound, "PUT", "/v1/me/remote/devices/"+pc+"/session",
		wireDocument(r.pc.claim(t, r.eve.session())), nil)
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
	r.atPC.do(http.StatusOK, "POST", r.entries(), wireDocument(entries[len(entries)-1]), &head)
	assert.EqualValues(t, 2, head.Sequence)
	got := r.atPC.do(http.StatusConflict, "POST", r.entries(), wireDocument(entries[0]), nil)
	assert.Contains(t, got, "remote.list_moved")
}

func TestDeviceRoutes_ARemovalEndsTheDevicesSession(t *testing.T) {
	r := newRemoteStack(t)
	removes, err := r.list.SignRemove(r.browser.object.ID(), 1_800_000_000_002, r.pc.object.ID(), r.pc.approval)
	require.NoError(t, err)
	r.atWeb.do(http.StatusOK, "GET", "/v1/me/remote", nil, nil)
	r.atPC.do(http.StatusOK, "POST", r.entries(), wireDocument(removes), nil)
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
	execSQL(t, r.s.pool, `UPDATE sessions SET created_at = now() - interval '11 minutes'`)
	got = r.atPC.do(http.StatusForbidden, "POST", "/v1/me/remote/lists", begin, nil)
	assert.Contains(t, got, "sign_in_again")
	execSQL(t, r.s.pool, `UPDATE sessions SET created_at = now() - interval '9 minutes'`)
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
