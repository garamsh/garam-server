//go:build integration

package integration_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam/lib/remote"
)

const waitingPath = "/v1/remote/waiting"

// readerStack is a remoteStack whose list has a phone too, which an
// app's session of ada's claimed and opened a reader token from.
type readerStack struct {
	remoteStack
	talk    talk
	phone   remoteDevice
	atPhone person
	served  *api.Server
	number  int64
}

func newReaderStack(t *testing.T) *readerStack {
	t.Helper()
	r := &readerStack{}
	r.remoteStack = newRemoteStackWith(t, func(p *pgxpool.Pool, srv *api.Server) {
		r.served = srv
		remoteOn(p, srv)
	})
	r.phone = newRemoteDevice(t, r.s.adaGRN, remote.KindPhone, remote.RoleViewer)
	adds := addedBy(t, r.list, r.pc, r.phone)
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(adds), nil)
	require.NoError(t, r.list.Take(adds))
	r.atPhone, _ = r.s.app(t)
	r.atPhone.claim(r.phone)
	r.talk = talk{ada: r.s.adaGRN, list: r.list}
	return r
}

func (r *readerStack) tokenPath(d remoteDevice) string {
	return "/v1/me/remote/devices/" + d.object.ID().String() + "/reader-token"
}

func (r *readerStack) open(t *testing.T) string {
	t.Helper()
	var opened apigen.RemoteReader
	r.atPhone.do(http.StatusCreated, "POST", r.tokenPath(r.phone), nil, &opened)
	return opened.Token
}

// send has the PC send the phone a kept envelope, which asks it to be
// woken where wake is true, and answers its head as sent.
func (r *readerStack) send(t *testing.T, wake bool) string {
	t.Helper()
	r.number++
	envelope := r.talk.seal(t, r.pc, r.phone, remote.ClassKept, r.number)
	body := wireEnvelope(envelope)
	body.Wake = &wake
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes", body, nil)
	return body.Envelope.Head
}

func (r *readerStack) reader(token string) person {
	return person{t: r.atPC.t, s: r.s, present: sessionBearer(token)}
}

func (r *readerStack) read(t *testing.T, token string) []string {
	t.Helper()
	var waiting apigen.RemoteWaiting
	r.reader(token).do(http.StatusOK, "GET", waitingPath, nil, &waiting)
	heads := []string{}
	for _, e := range waiting.Envelopes {
		heads = append(heads, e.Head)
	}
	return heads
}

func TestDeviceReader_GivesWhatThePhoneWasWokenFor(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	assert.Empty(t, r.read(t, token))

	var woken []string
	for range 6 {
		woken = append([]string{r.send(t, true)}, woken...)
		r.send(t, false)
	}
	waiting := func() int { return countRows(t, r.s.pool, `SELECT count(*) FROM remote_envelopes`) }
	before := waiting()

	assert.Equal(t, woken[:5], r.read(t, token), "the newest five that asked to wake it")
	assert.Equal(t, woken[:5], r.read(t, token), "reading takes nothing")
	assert.Equal(t, before, waiting())
	assert.Zero(t, countRows(t, r.s.pool, `SELECT count(*) FROM remote_streams`), "nor connects the device")

	execSQL(t, r.s.pool, `UPDATE remote_envelopes SET ends_at = now() - interval '1 second'`)
	assert.Empty(t, r.read(t, token), "none that ended")
}

func TestDeviceReader_AnotherDevicesEnvelopesAreNotRead(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	body := wireEnvelope(r.talk.seal(t, r.phone, r.pc, remote.ClassKept, 1))
	wake := true
	body.Wake = &wake
	r.atPhone.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes", body, nil)

	assert.Empty(t, r.read(t, token))
}

// A browser takes none of the places a read has, however it asks.
func TestDeviceReader_OnlyAHostWakes(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	hosts := r.send(t, true)
	wake := true
	for number := range int64(5) {
		body := wireEnvelope(r.talk.seal(t, r.browser, r.phone, remote.ClassKept, number+1))
		body.Wake = &wake
		r.atWeb.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes", body, nil)
	}

	assert.Equal(t, []string{hosts}, r.read(t, token))
}

func TestDeviceReader_IsAPhonesOwnSessionToOpen(t *testing.T) {
	r := newReaderStack(t)
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	other := r.atPC.do(http.StatusForbidden, "POST", r.tokenPath(r.phone), nil, nil)
	assert.Contains(t, other, "remote.other_device")
	pc := r.atPC.do(http.StatusBadRequest, "POST", r.tokenPath(r.pc), nil, nil)
	assert.Contains(t, pc, "remote.reader")
	r.eve.do(http.StatusForbidden, "POST", r.tokenPath(r.phone), nil, nil)

	var opened apigen.RemoteReader
	status, header, answer := r.answered(t, "POST", r.tokenPath(r.phone), r.atPhone.present)
	require.Equal(t, http.StatusCreated, status, answer)
	assert.Equal(t, "no-store", header.Get("Cache-Control"))
	r.atPhone.do(http.StatusCreated, "POST", r.tokenPath(r.phone), nil, &opened)
	require.True(t, strings.HasPrefix(opened.Token, "grm_reader_"), "it has its own front")
	assert.Len(t, strings.TrimPrefix(opened.Token, "grm_reader_"), 43, "256 bits")
	assert.WithinDuration(t, time.Now().Add(30*24*time.Hour), opened.ExpiresAt, time.Minute)

	assert.Zero(t, countRows(t, r.s.pool, `SELECT count(*) FROM remote_reader_tokens WHERE token_hash = $1
		OR position($1 in token_hash) > 0`, opened.Token), "the token itself is not kept")
	r.read(t, opened.Token)
	assert.NotContains(t, logged.String(), strings.TrimPrefix(opened.Token, "grm_reader_"))
}

// A token is kept only while the session that asks is still the
// phone's.
func TestDeviceReader_ASessionThatIsNoLongerThePhonesKeepsNone(t *testing.T) {
	r := newReaderStack(t)
	var pcs string
	require.NoError(t, r.s.pool.QueryRow(t.Context(),
		`SELECT session_id::text FROM remote_devices WHERE kind = 'pc'`).Scan(&pcs))
	service := device.NewService(devicepg.New(r.s.pool), time.Now)

	_, err := service.OpenReader(t.Context(), r.s.adaGRN, pcs, r.phone.object.ID(), "a hash")

	assert.ErrorIs(t, err, device.ErrOtherDevice)
	assert.Zero(t, countRows(t, r.s.pool, `SELECT count(*) FROM remote_reader_tokens`))
}

// answered is what a request is answered, its headers with it, from the
// server's own routes.
func (r *readerStack) answered(
	t *testing.T, method, path string, present func(*http.Request),
) (int, http.Header, string) {
	t.Helper()
	handler := apigen.HandlerWithOptions(r.served, apigen.StdHTTPServerOptions{
		BaseRouter: r.served.Router(http.NewServeMux()), ErrorHandlerFunc: api.BindingError})
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	present(req)
	w := httptest.NewRecorder()
	func() {
		// A route this stack wires no service for panics, past any
		// refusal it has.
		defer func() {
			if recover() != nil {
				w.Code = http.StatusInternalServerError
			}
		}()
		handler.ServeHTTP(w, req)
	}()
	return w.Code, w.Header(), w.Body.String()
}

var pathMember = regexp.MustCompile(`\{[^}]*\}`)

// routes keeps the patterns a handler registers.
type routes struct {
	*http.ServeMux
	patterns []string
}

func (r *routes) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
	r.ServeMux.HandleFunc(pattern, h)
}

func TestDeviceReader_TheTokenOpensNoOtherRoute(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	all := &routes{ServeMux: http.NewServeMux()}
	apigen.HandlerWithOptions(r.served, apigen.StdHTTPServerOptions{BaseRouter: all})
	require.Greater(t, len(all.patterns), 400)

	never := "grm_reader_" + strings.Repeat("A", 43)
	for _, pattern := range all.patterns {
		method, path, _ := strings.Cut(pattern, " ")
		path = pathMember.ReplaceAllString(path, r.phone.object.ID().String())
		if path == waitingPath {
			continue
		}
		with, _, _ := r.answered(t, method, path, sessionBearer(token))
		without, _, _ := r.answered(t, method, path, sessionBearer(never))
		assert.Equal(t, without, with, "%s is answered as to a token that never was", pattern)
		if strings.HasPrefix(path, "/v1/me/remote") {
			assert.Equal(t, http.StatusUnauthorized, with, pattern)
		}
	}
}

func TestDeviceReader_NothingElseReadsWhatWaits(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	_, app := r.s.app(t)

	for name, present := range map[string]func(*http.Request){
		"nothing":           func(*http.Request) {},
		"a browser session": sessionCookie(r.s.ada),
		"an app's session":  sessionBearer(app),
		"a token as cookie": func(req *http.Request) {
			req.AddCookie(&http.Cookie{Name: "garam_session", Value: token})
		},
		"another token": sessionBearer("grm_reader_" + strings.Repeat("A", 43)),
	} {
		status, _, answer := r.answered(t, "GET", waitingPath, present)
		assert.Equal(t, http.StatusUnauthorized, status, "%s: %s", name, answer)
	}
	for _, header := range []string{"Origin", "Sec-Fetch-Site", "Sec-Fetch-Mode"} {
		status, _, _ := r.answered(t, "GET", waitingPath, func(req *http.Request) {
			sessionBearer(token)(req)
			req.Header.Set(header, "same-origin")
		})
		assert.Equal(t, http.StatusForbidden, status, header)
	}
}

func TestDeviceReader_ANewTokenEndsTheOneBefore(t *testing.T) {
	r := newReaderStack(t)
	first := r.open(t)
	second := r.open(t)

	r.reader(first).do(http.StatusUnauthorized, "GET", waitingPath, nil, nil)
	r.read(t, second)
}

func TestDeviceReader_EndsWithWhatMadeItThePhones(t *testing.T) {
	const phoneSession = `(SELECT session_id FROM remote_devices WHERE kind = 'phone')`
	for name, tc := range map[string]struct {
		end func(t *testing.T, r *readerStack)
		// kept is that the row stays, and reads nothing.
		kept bool
	}{
		"a removal": {end: func(t *testing.T, r *readerStack) {
			removal, err := r.list.SignRemove(r.phone.object.ID(), 1_800_000_000_002,
				r.pc.object.ID(), r.pc.approval)
			require.NoError(t, err)
			r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(removal), nil)
		}},
		"a sign-out": {end: func(t *testing.T, r *readerStack) {
			execSQL(t, r.s.pool, `DELETE FROM sessions WHERE id = `+phoneSession)
		}},
		"another session in its place": {end: func(t *testing.T, r *readerStack) {
			next, _ := r.s.app(t)
			next.claim(r.phone)
		}},
		"its 30 days": {kept: true, end: func(t *testing.T, r *readerStack) {
			execSQL(t, r.s.pool, `UPDATE remote_reader_tokens SET expires_at = now()`)
		}},
		"a lapsed session": {kept: true, end: func(t *testing.T, r *readerStack) {
			execSQL(t, r.s.pool, `UPDATE sessions SET expires_at = now(), refresh_expires_at = now()
				WHERE id = `+phoneSession)
		}},
		"a closing account": {kept: true, end: func(t *testing.T, r *readerStack) {
			execSQL(t, r.s.pool, `UPDATE users SET deletion_requested_at = now(),
				deletion_due_at = now() + interval '7 days' WHERE grn = $1`,
				r.s.adaGRN.String())
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReaderStack(t)
			token := r.open(t)
			r.send(t, true)
			require.Len(t, r.read(t, token), 1)

			tc.end(t, r)

			r.reader(token).do(http.StatusUnauthorized, "GET", waitingPath, nil, nil)
			want := 0
			if tc.kept {
				want = 1
			}
			assert.Equal(t, want, countRows(t, r.s.pool, `SELECT count(*) FROM remote_reader_tokens`))
		})
	}
}

func TestDeviceReader_APhoneIsReadForSoOftenAMinute(t *testing.T) {
	r := newReaderStack(t)
	token := r.open(t)
	for range 30 {
		r.read(t, token)
	}
	status, header, _ := r.answered(t, "GET", waitingPath, sessionBearer(token))
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "60", header.Get("Retry-After"))

	again := r.open(t)
	r.reader(again).do(http.StatusTooManyRequests, "GET", waitingPath, nil, nil)

	execSQL(t, r.s.pool, `UPDATE remote_reader_tokens SET window_at = now() - interval '61 seconds'`)
	r.read(t, again)
}
