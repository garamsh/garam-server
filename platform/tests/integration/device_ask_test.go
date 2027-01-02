package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
)

// listeningAsks is an AskFeed of this process's own that listens already.
func listeningAsks(t *testing.T, p *pgxpool.Pool) *devicepg.AskFeed {
	t.Helper()
	feed := devicepg.NewAskFeed()
	ctx, cancel := context.WithCancel(context.Background())
	listening, done := make(chan struct{}), make(chan struct{})
	channel := feed.Listening()
	channel.Connected = func() { close(listening) }
	go func() {
		defer close(done)
		_ = pglisten.Listen(ctx, p, channel)
	}()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-listening:
	case <-time.After(10 * time.Second):
		t.Fatal("the feed does not listen")
	}
	return feed
}

// askingStack is a stack with a list of a PC, and a phone signed in that is in
// none.
func askingStack(t *testing.T, beat time.Duration) (remoteStack, person) {
	t.Helper()
	r := newRemoteStackWith(t, streaming(t, func(p *pgxpool.Pool) api.RemoteStreams {
		return api.RemoteStreams{Changes: heard(t, p), Beat: time.Hour,
			Asks: listeningAsks(t, p), AskWait: 2 * time.Second, AskBeat: beat}
	}))
	phone, _ := r.s.app(t)
	return r, phone
}

func askID(n byte) string {
	return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{n}, 16))
}

func (p person) followRequests() stream {
	p.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	p.t.Cleanup(cancel)
	return p.followPath(ctx, "/v1/me/remote/requests/stream")
}

// askReply is what a request is answered with, once it is.
type askReply struct {
	status int
	body   string
}

// ask sends a request and answers where its answer will be.
func (p person) ask(body apigen.RemoteAskBegin) <-chan askReply {
	p.t.Helper()
	sent, err := json.Marshal(body)
	require.NoError(p.t, err)
	out := make(chan askReply, 1)
	go func() {
		status, got := p.s.call(p.t, "POST", "/v1/me/remote/asks", bytes.NewReader(sent), "application/json", p.present)
		out <- askReply{status, got}
	}()
	return out
}

func ofSession(n byte, session string) apigen.RemoteAskBegin {
	return apigen.RemoteAskBegin{Ask: askID(n), Way: "qr", Session: &session}
}

func ofDevice(n byte, d remoteDevice) apigen.RemoteAskBegin {
	id := d.object.ID().String()
	return apigen.RemoteAskBegin{Ask: askID(n), Way: "qr", Device: &id}
}

func (p person) answer(ask, said string) {
	p.t.Helper()
	p.do(http.StatusNoContent, "POST", "/v1/me/remote/asks/"+ask+"/answer",
		apigen.RemoteAskAnswer{Answer: apigen.RemoteAskAnswerAnswer(said)}, nil)
}

func (p person) askable() []apigen.RemoteAskablePc {
	p.t.Helper()
	var out apigen.RemoteAskablePcs
	p.do(http.StatusOK, "GET", "/v1/me/remote/requests/pcs", nil, &out)
	return out.Pcs
}

// opened waits until the PC is seen to be askable.
func opened(t *testing.T, phone person, pcs int) {
	t.Helper()
	require.Eventually(t, func() bool { return len(phone.askable()) == pcs }, 5*time.Second, 20*time.Millisecond)
}

func TestDeviceAsk_APCWithRemoteUseOffIsAskedAndOnlyItsAnswerIsTaken(t *testing.T) {
	r, phone := askingStack(t, time.Hour)
	pc, _ := r.s.app(t)
	stream := pc.followRequests()
	opened(t, phone, 1)
	shown := phone.askable()[0]
	assert.Equal(t, pc.session(), shown.Session)
	assert.Nil(t, shown.Device, "it is in no list")

	got := phone.ask(ofSession(1, shown.Session))
	var said apigen.RemoteAsk
	stream.next("ask", &said)
	assert.Equal(t, askID(1), said.Ask)
	assert.Equal(t, phone.session(), said.Session)
	other, _ := r.s.app(t)
	for _, not := range []person{other, phone, r.atPC} {
		not.answer(said.Ask, "refused")
	}
	pc.answer(askID(2), "refused")
	pc.answer(said.Ask, "opened")
	answered := <-got
	require.Equal(t, http.StatusOK, answered.status, answered.body)
	assert.JSONEq(t, `{"answer":"opened"}`, answered.body)

	// A request that only others answer is answered by nobody.
	got = phone.ask(ofSession(3, shown.Session))
	stream.next("ask", nil)
	other.answer(askID(3), "opened")
	answered = <-got
	assert.Equal(t, http.StatusConflict, answered.status)
	assert.Contains(t, answered.body, "remote.pc_off")
}

// A row that counted a session before it held a stream still goes with
// that session, and names the listed PC it claimed.
func TestDeviceAsk_AStreamTakesItsSessionWhereTheRowIsThereAlready(t *testing.T) {
	r, phone := askingStack(t, time.Hour)
	pc, _ := r.s.app(t)
	pc.followRequests()
	opened(t, phone, 1)
	execSQL(t, r.s.pool, `UPDATE remote_asks SET session_id = NULL`)

	pc.followRequests()

	require.Eventually(t, func() bool {
		var with int
		require.NoError(t, r.s.pool.QueryRow(t.Context(), `SELECT count(*) FROM remote_asks WHERE session_id IS NOT NULL`).Scan(&with))
		return with == 1
	}, 5*time.Second, 50*time.Millisecond)
}

func TestDeviceAsk_APCTakesFiveAnHour(t *testing.T) {
	r, phone := askingStack(t, time.Hour)
	pc, _ := r.s.app(t)
	stream := pc.followRequests()
	opened(t, phone, 1)
	session := pc.session()
	for n := range byte(5) {
		got := phone.ask(ofSession(n, session))
		stream.next("ask", nil)
		pc.answer(askID(n), "locked")
		require.Equal(t, http.StatusOK, (<-got).status)
	}
	sixth := <-phone.ask(ofSession(9, session))
	assert.Equal(t, http.StatusTooManyRequests, sixth.status, sixth.body)
	assert.Contains(t, sixth.body, "remote.ask_limit")
	stream.quiet()

	// An hour later it is asked again.
	execSQL(t, r.s.pool, `UPDATE remote_asks SET asked = ARRAY(SELECT at - interval '61 minutes' FROM unnest(asked) AS at)`)
	got := phone.ask(ofSession(10, session))
	stream.next("ask", nil)
	pc.answer(askID(10), "opened")
	assert.Equal(t, http.StatusOK, (<-got).status)
}

func TestDeviceAsk_AListedPCIsAskedOnWhicheverStreamItHolds(t *testing.T) {
	r, phone := askingStack(t, time.Hour)

	none := <-phone.ask(ofDevice(1, r.pc))
	assert.Equal(t, http.StatusConflict, none.status, "it holds no stream")
	assert.Contains(t, none.body, "remote.pc_off")

	// With remote use off it holds the stream for requests.
	ctx, closing := context.WithCancel(context.Background())
	off := r.atPC.followPath(ctx, "/v1/me/remote/requests/stream")
	opened(t, phone, 1)
	shown := phone.askable()[0]
	require.NotNil(t, shown.Device)
	assert.Equal(t, r.pc.object.ID().String(), *shown.Device)
	got := phone.ask(ofDevice(2, r.pc))
	off.next("ask", nil)
	r.atPC.answer(askID(2), "opened")
	require.Equal(t, http.StatusOK, (<-got).status)
	closing()
	opened(t, phone, 0)

	// With it on, its device's.
	on := r.atPC.follow(r.pc)
	on.next("list", nil)
	on.next("ready", nil)
	got = phone.ask(ofDevice(3, r.pc))
	var said apigen.RemoteAsk
	on.next("ask", &said)
	assert.Equal(t, askID(3), said.Ask)
	r.atPC.answer(said.Ask, "opened")
	answered := <-got
	require.Equal(t, http.StatusOK, answered.status, answered.body)
}

func TestDeviceAsk_WhoAsksAndWhatIsAsked(t *testing.T) {
	r, phone := askingStack(t, time.Hour)
	listed := <-r.atPC.ask(ofDevice(1, r.pc))
	assert.Equal(t, http.StatusConflict, listed.status)
	assert.Contains(t, listed.body, "remote.listed")

	r.atWeb.do(http.StatusForbidden, "GET", "/v1/me/remote/requests/stream", nil, nil)
	r.atWeb.do(http.StatusForbidden, "GET", "/v1/me/remote/requests/pcs", nil, nil)

	session := "x"
	both := ofDevice(2, r.pc)
	both.Session = &session
	for name, body := range map[string]apigen.RemoteAskBegin{
		"both a device and a session": both,
		"neither":                     {Ask: askID(2), Way: "qr"},
		"by numbers":                  {Ask: askID(2), Way: "numbers", Session: &session},
		"a short ID":                  {Ask: "AAAA", Way: "qr", Session: &session},
	} {
		assert.Equal(t, http.StatusBadRequest, (<-phone.ask(body)).status, name)
	}
}

// A PC with remote use off hears requests and nothing else, and has one
// stream for them.
func TestDeviceAsk_TheStreamSaysRequestsAloneAndTheNewestIsTheSessions(t *testing.T) {
	r, phone := askingStack(t, 200*time.Millisecond)
	older := r.atPC.followRequests()
	opened(t, phone, 1)
	r.sendToPC(t, "kept", 1)
	older.quiet()
	newer := r.atPC.followRequests()
	older.ends()
	got := phone.ask(ofDevice(1, r.pc))
	newer.next("ask", nil)
	r.atPC.answer(askID(1), "refused")
	assert.Equal(t, http.StatusOK, (<-got).status)
}

func TestDeviceAsk_AnApprovalForARequestTakesTheAskersPartsAlone(t *testing.T) {
	r, phone := askingStack(t, time.Hour)
	asker := phone.session()
	approval := askID(7)
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/approvals",
		apigen.RemoteApprovalBegin{Approval: approval, Way: "qr", For: &asker}, nil)
	// Begun again for nobody, it is another approval under the same ID.
	r.atPC.do(http.StatusConflict, "POST", "/v1/me/remote/approvals",
		apigen.RemoteApprovalBegin{Approval: approval, Way: "qr"}, nil)

	value := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	part := "/v1/me/remote/approvals/" + approval + "/parts/proof"
	other, _ := r.s.app(t)
	for _, not := range []person{other, r.atPC, r.atWeb} {
		assert.Contains(t, not.do(http.StatusForbidden, "PUT", part, apigen.RemoteApprovalPart{Value: &value}, nil),
			"remote.other_device")
	}
	phone.do(http.StatusOK, "PUT", part, apigen.RemoteApprovalPart{Value: &value}, nil)
}
