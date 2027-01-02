package integration_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// heard is a feed of this process's own that listens already.
func heard(t *testing.T, p *pgxpool.Pool) *devicepg.Feed {
	t.Helper()
	feed := devicepg.NewFeed()
	ctx, cancel := context.WithCancel(context.Background())
	listening := make(chan struct{})
	done := make(chan struct{})
	channel := feed.Listening()
	connected := channel.Connected
	channel.Connected = func() {
		connected()
		close(listening)
	}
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

// streaming serves the stack's remote routes with streams of the test's.
func streaming(t *testing.T, streams func(*pgxpool.Pool) api.RemoteStreams) func(*pgxpool.Pool, *api.Server) {
	return func(p *pgxpool.Pool, srv *api.Server) {
		srv.WithRemoteDevices(device.NewService(devicepg.New(p), time.Now), streams(p))
	}
}

// announced are streams that only an announcement wakes.
func announced(t *testing.T, stopping <-chan struct{}) func(*pgxpool.Pool) api.RemoteStreams {
	return func(p *pgxpool.Pool) api.RemoteStreams {
		return api.RemoteStreams{Asks: devicepg.NewAskFeed(), Changes: heard(t, p), Beat: time.Hour, Stopping: stopping}
	}
}

// pod is another process of the API over the same database.
func (s *deviceStack) pod(t *testing.T) *deviceStack {
	t.Helper()
	p := s.pool
	srv := api.NewServer(userpg.New(p), orgsOn(p), botpg.NewExecutionStore(p), nil, nil,
		authnpg.NewSessionStore(p), nil, nil, nil, nil, newCurrentDecisions(p), nil,
		api.Config{SessionTTL: time.Hour})
	streaming(t, announced(t, nil))(p, srv)
	server := httptest.NewServer(http.StripPrefix("/api", apigen.HandlerWithOptions(srv,
		apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError})))
	t.Cleanup(server.Close)
	other := *s
	other.url = server.URL
	return &other
}

type event struct{ name, data string }

// stream is an open stream of one device.
type stream struct {
	t      *testing.T
	events chan event
}

// follow opens the stream of d with p's session.
func (p person) follow(d remoteDevice) stream {
	p.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	p.t.Cleanup(cancel)
	return p.followWith(ctx, d)
}

// followWith is follow until ctx ends.
func (p person) followWith(ctx context.Context, d remoteDevice) stream {
	p.t.Helper()
	return p.followPath(ctx, "/v1/me/remote/devices/"+d.object.ID().String()+"/stream")
}

// followPath opens the event stream at path until ctx ends.
func (p person) followPath(ctx context.Context, path string) stream {
	p.t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.s.url+"/api"+path, nil)
	require.NoError(p.t, err)
	p.present(req)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(p.t, err)
	require.Equal(p.t, http.StatusOK, resp.StatusCode)
	out := stream{t: p.t, events: make(chan event, 64)}
	go func() {
		defer close(out.events)
		defer func() { _ = resp.Body.Close() }()
		lines := bufio.NewScanner(resp.Body)
		lines.Buffer(nil, 1<<20)
		var next event
		for lines.Scan() {
			switch line := lines.Text(); {
			case strings.HasPrefix(line, "event: "):
				next.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				next.data = strings.TrimPrefix(line, "data: ")
				out.events <- next
			}
		}
	}()
	return out
}

// next reads the next event, which is of this name, into out.
func (s stream) next(name string, out any) {
	s.t.Helper()
	select {
	case got, open := <-s.events:
		require.True(s.t, open, "the stream ended before %s", name)
		require.Equal(s.t, name, got.name, got.data)
		if out != nil {
			require.NoError(s.t, json.Unmarshal([]byte(got.data), out))
		}
	case <-time.After(10 * time.Second):
		s.t.Fatalf("no %s event", name)
	}
}

// ends waits for the stream to be closed, with nothing more said but
// what names.
func (s stream) ends(names ...string) {
	s.t.Helper()
	late := time.After(10 * time.Second)
	for {
		select {
		case got, open := <-s.events:
			if !open {
				return
			}
			require.Contains(s.t, names, got.name, got.data)
		case <-late:
			s.t.Fatal("the stream stays open")
		}
	}
}

// quiet holds that the stream says nothing for a while.
func (s stream) quiet() {
	s.t.Helper()
	select {
	case got, open := <-s.events:
		require.True(s.t, open, "the stream ended")
		s.t.Fatalf("an unasked %s event: %s", got.name, got.data)
	case <-time.After(500 * time.Millisecond):
	}
}

// send seals a word of the PC to the browser and hands it to garam.
func (r remoteStack) send(t *testing.T, at person, class remote.Class, number int64) apigen.RemoteEnvelope {
	t.Helper()
	w := talk{ada: r.s.adaGRN, list: r.list}
	body := wireEnvelope(w.seal(t, r.pc, r.browser, class, number))
	at.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes", body, nil)
	return body.Envelope
}

func TestDeviceStream_SaysWhatWaitsAndThenWhatComes(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	other := r.atPC
	other.s = r.s.pod(t)
	kept := r.send(t, other, remote.ClassKept, 1)

	web := r.atWeb.follow(r.browser)
	var list apigen.RemoteList
	web.next("list", &list)
	assert.EqualValues(t, 2, list.Sequence)
	var envelope apigen.RemoteEnvelope
	web.next("envelope", &envelope)
	assert.Equal(t, kept, envelope)
	var ready apigen.RemoteReady
	web.next("ready", &ready)
	assert.Equal(t, []apigen.RemoteKept{{From: r.pc.object.ID().String(), Number: 1}}, ready.Kept)
	web.quiet()

	// Sent through another process than the stream's.
	live := r.send(t, other, remote.ClassLive, 1)
	web.next("envelope", &envelope)
	assert.Equal(t, live, envelope)
	held := `SELECT count(*) FROM remote_envelopes`
	require.Eventually(t, func() bool { return countRows(t, r.s.pool, held) == 1 }, 5*time.Second, 20*time.Millisecond,
		"a live one is sent once")
	web.quiet()

	// A kept one that ends is said as its head alone.
	execSQL(t, r.s.pool, `UPDATE remote_envelopes SET ends_at = now() - interval '1 second'`)
	var ended apigen.RemoteEndedEnvelope
	web.next("ended", &ended)
	assert.Equal(t, kept.Head, ended.Head)

	// Until it is taken it comes again on each stream.
	again := r.atWeb.follow(r.browser)
	again.next("list", nil)
	again.next("ended", nil)
	again.next("ready", nil)
	web.ends()
}

func TestDeviceStream_TellsWhatChanged(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	r.atPC.claim(r.pc)
	pc := r.atPC.follow(r.pc)
	pc.next("list", nil)
	pc.next("ready", nil)
	var page apigen.RemoteDevicePage

	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	web := r.atWeb.followWith(ctx, r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	var presence apigen.RemoteDevicePresence
	pc.next("device", &presence)
	assert.Equal(t, apigen.RemoteDevicePresence{Device: r.browser.object.ID().String(), Connected: true}, presence)
	r.atPC.do(http.StatusOK, "GET", "/v1/me/remote/devices", nil, &page)
	assert.True(t, page.Devices[1].Connected)

	w := talk{ada: r.s.adaGRN, list: r.list}
	var state apigen.RemoteEnvelopeState
	r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes",
		wireEnvelope(w.seal(t, r.pc, r.browser, remote.ClassLive, 1)), &state)
	assert.Equal(t, apigen.RemoteEnvelopeStateStateSent, state.State)
	web.next("envelope", nil)

	r.atPC.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.pc.object.ID().String()+"/key-document",
		wireDocument(r.pc.keys(t, 2)), nil)
	var keys apigen.RemoteDeviceId
	web.next("keys", &keys)
	assert.Equal(t, r.pc.object.ID().String(), keys.Device)
	pc.next("keys", nil)

	leave()
	pc.next("device", &presence)
	assert.False(t, presence.Connected)
	assert.NotNil(t, presence.LastConnectedAt)
	r.atPC.do(http.StatusOK, "GET", "/v1/me/remote/devices", nil, &page)
	assert.False(t, page.Devices[1].Connected)
	assert.NotNil(t, page.Devices[1].LastConnectedAt)
}

// openBoth opens the streams of the PC and of the browser.
func (r remoteStack) openBoth(t *testing.T) (pc, web stream) {
	t.Helper()
	r.atPC.claim(r.pc)
	pc = r.atPC.follow(r.pc)
	pc.next("list", nil)
	pc.next("ready", nil)
	web = r.atWeb.follow(r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	pc.next("device", nil)
	return pc, web
}

func TestDeviceStream_EndsWithTheDevicesRemoval(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	pc, web := r.openBoth(t)
	removes, err := r.list.SignRemove(r.browser.object.ID(), 1_800_000_000_002, r.pc.object.ID(), r.pc.approval)
	require.NoError(t, err)
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(removes), nil)
	web.ends()
	var list apigen.RemoteList
	pc.next("list", &list)
	assert.EqualValues(t, 3, list.Sequence)
}

func TestDeviceStream_EndsWithASignOutAndALeaving(t *testing.T) {
	for name, out := range map[string]func(*testing.T, remoteStack){
		"a sign-out": func(t *testing.T, r remoteStack) {
			req := &http.Request{Header: http.Header{}}
			r.atWeb.present(req)
			web, err := req.Cookie("garam_session")
			require.NoError(t, err)
			require.NoError(t, authnpg.NewSessionStore(r.s.pool).Delete(t.Context(), web.Value))
		},
		"a leaving without a session": func(t *testing.T, r remoteStack) {
			added, _ := r.list.Newest()
			person{t: t, s: r.s}.do(http.StatusNoContent, "POST", "/v1/remote/leavings",
				wireDocument(r.browser.leaving(t, added)), nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
			added, _ := r.list.Newest()
			r.atWeb.do(http.StatusNoContent, "PUT",
				"/v1/me/remote/devices/"+r.browser.object.ID().String()+"/leaving",
				wireDocument(r.browser.leaving(t, added)), nil)
			pc, web := r.openBoth(t)
			out(t, r)
			web.ends()
			var leaving apigen.RemoteSignedDocument
			pc.next("leaving", &leaving)
			assert.Equal(t, wireDocument(r.browser.leaving(t, added)).Document, leaving.Document)
		})
	}
}

// The end of an app's session closes its device's stream without waiting
// for a beat.
func TestDeviceStream_EndsWithThePCsSignOut(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	pc, _ := r.openBoth(t)
	id := r.pc.object.ID()
	execSQL(t, r.s.pool, `DELETE FROM sessions WHERE id =
		(SELECT session_id FROM remote_devices WHERE device_id = $1)`, id[:])
	pc.ends()
}

// A sign-out that comes while a stream is reading is heard of before the
// stream writes what it read.
func TestDeviceStream_SaysNothingReadAfterItsSessionEnded(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	ctx := t.Context()
	added, _ := r.list.Newest()
	r.atWeb.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.browser.object.ID().String()+"/leaving",
		wireDocument(r.browser.leaving(t, added)), nil)
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	req := &http.Request{Header: http.Header{}}
	r.atWeb.present(req)
	cookie, err := req.Cookie("garam_session")
	require.NoError(t, err)

	// The stream is held at its first read, past its check.
	held, err := r.s.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(context.WithoutCancel(ctx)) }()
	_, err = held.Exec(ctx, `LOCK TABLE remote_lists IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	execSQL(t, r.s.pool, `SELECT pg_notify('garam_remote', $1)`, r.s.adaGRN.String())
	require.Eventually(t, func() bool {
		return countRows(t, r.s.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%GetHead %'`) == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, authnpg.NewSessionStore(r.s.pool).Delete(ctx, cookie.Value))
	require.NoError(t, held.Rollback(ctx))
	web.ends()
}

// All that waits comes before ready, a sender's in the order of its
// numbers, and ready names no number given while it was being read.
func TestDeviceStream_IsReadyOnlyAfterAllThatItNames(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	ctx := t.Context()
	var sent []apigen.RemoteEnvelope
	for number := range int64(3) {
		sent = append(sent, r.send(t, r.atPC, remote.ClassKept, number+1))
	}

	// The stream is held where it reads what waits, and a number is given
	// meanwhile.
	held, err := r.s.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(context.WithoutCancel(ctx)) }()
	_, err = held.Exec(ctx, `LOCK TABLE remote_envelopes IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	require.Eventually(t, func() bool {
		return countRows(t, r.s.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%ListEnvelopeNames %'`) == 1
	}, 5*time.Second, 10*time.Millisecond)
	_, err = held.Exec(ctx, `UPDATE remote_kept_numbers SET number = 4`)
	require.NoError(t, err)
	require.NoError(t, held.Commit(ctx))

	for _, one := range sent {
		var envelope apigen.RemoteEnvelope
		web.next("envelope", &envelope)
		assert.Equal(t, one, envelope)
	}
	var ready apigen.RemoteReady
	web.next("ready", &ready)
	assert.Equal(t, []apigen.RemoteKept{{From: r.pc.object.ID().String(), Number: 3}}, ready.Kept)
}

// silent are changes that wake no stream.
type silent struct{}

func (silent) Follow(grn.GRN) (<-chan struct{}, func()) { return nil, func() {} }

// heldAt makes the stream opened next wait where it reads of table,
// the query of which is named, until the answered transaction ends.
func (r remoteStack) heldAt(t *testing.T, table, query string) (pgx.Tx, func()) {
	t.Helper()
	held, err := r.s.pool.Begin(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = held.Rollback(context.Background()) })
	_, err = held.Exec(t.Context(), `LOCK TABLE `+table+` IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	return held, func() {
		t.Helper()
		require.Eventually(t, func() bool {
			return countRows(t, r.s.pool, `SELECT count(*) FROM pg_stat_activity
				WHERE wait_event_type = 'Lock' AND query LIKE '%`+query+` %'`) == 1
		}, 5*time.Second, 10*time.Millisecond)
	}
}

const countLive = `SELECT count(*) FROM remote_envelopes WHERE class = 'live'`

// sendToPC seals a word of the browser and hands it to garam.
func (r remoteStack) sendToPC(t *testing.T, class remote.Class, number int64) {
	t.Helper()
	w := talk{ada: r.s.adaGRN, list: r.list}
	r.atWeb.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes",
		wireEnvelope(w.seal(t, r.browser, r.pc, class, number)), nil)
}

func TestDeviceStream_TellsAChangeThatCameWhileItBegan(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	ctx := t.Context()
	held, waits := r.heldAt(t, "remote_envelopes", "ListEnvelopeNames")
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	waits()
	r.atPC.do(http.StatusNoContent, "PUT", "/v1/me/remote/devices/"+r.pc.object.ID().String()+"/key-document",
		wireDocument(r.pc.keys(t, 2)), nil)
	require.NoError(t, held.Commit(ctx))
	web.next("ready", nil)
	var keys apigen.RemoteDeviceId
	web.next("keys", &keys)
	assert.Equal(t, r.pc.object.ID().String(), keys.Device)
}

// A device reads on hearing the list, so what a change is told against
// is read before.
func TestDeviceStream_SaysTheListAfterReadingWhatItTellsChangesOf(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	held, waits := r.heldAt(t, "remote_key_documents", "ListDevices")
	web := r.atWeb.follow(r.browser)
	waits()
	web.quiet()
	require.NoError(t, held.Rollback(t.Context()))
	web.next("list", nil)
	web.next("ready", nil)
}

func TestDeviceStream_NamesTheLastNumberOfASenderThatIsStillThere(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	r.sendToPC(t, remote.ClassKept, 2)
	r.sendToPC(t, remote.ClassKept, 1)
	// What a device took is not named by what waits, and its number is.
	execSQL(t, r.s.pool, `DELETE FROM remote_envelopes`)

	var ready apigen.RemoteReady
	pc := r.atPC.follow(r.pc)
	pc.next("list", nil)
	pc.next("ready", &ready)
	assert.Equal(t, []apigen.RemoteKept{{From: r.browser.object.ID().String(), Number: 2}}, ready.Kept)

	added, _ := r.list.Newest()
	person{t: t, s: r.s}.do(http.StatusNoContent, "POST", "/v1/remote/leavings",
		wireDocument(r.browser.leaving(t, added)), nil)
	pc = r.atPC.follow(r.pc)
	pc.next("list", nil)
	pc.next("ready", &ready)
	assert.Empty(t, ready.Kept, "a sender that left")
}

func TestDeviceStream_AreOfAnAccountAtMostSoMany(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, func(*pgxpool.Pool) api.RemoteStreams {
		return api.RemoteStreams{Asks: devicepg.NewAskFeed(), Changes: silent{}, Beat: time.Hour}
	}))
	for range api.StreamsOfAnAccount {
		r.atWeb.follow(r.browser).next("list", nil)
	}
	// One that is taken stays open, so the answer is waited for briefly.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		r.s.url+"/api/v1/me/remote/devices/"+r.browser.object.ID().String()+"/stream", nil)
	require.NoError(t, err)
	r.atWeb.present(req)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
}

// A live envelope is deleted by the stream that wrote it, once it did and
// while it is still the device's.
func TestDeviceStream_KeepsALiveEnvelopeItMayNotHaveDelivered(t *testing.T) {
	for name, lose := range map[string]string{
		"written to nobody, as the session lapsed": `UPDATE sessions SET expires_at = now(), refresh_expires_at = now()
			WHERE id = (SELECT session_id FROM remote_devices WHERE device_id = $1)`,
		"written by a stream a newer one replaced": `UPDATE remote_streams SET stream_id = gen_random_uuid()
			WHERE device_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
			r.sendToPC(t, remote.ClassLive, 1)
			held, waits := r.heldAt(t, "remote_envelopes", "ListEnvelopeNames")
			pc := r.atPC.follow(r.pc)
			pc.next("list", nil)
			waits()
			id := r.pc.object.ID()
			_, err := held.Exec(t.Context(), lose, id[:])
			require.NoError(t, err)
			require.NoError(t, held.Commit(t.Context()))
			pc.ends("envelope")
			assert.Equal(t, 1, countRows(t, r.s.pool, countLive))
		})
	}
}

// A long send looks between its envelopes for the process's stop and for
// a newer stream.
func TestDeviceStream_StopsSendingWhereItIsOver(t *testing.T) {
	stopping := make(chan struct{})
	for name, one := range map[string]struct {
		beat     time.Duration
		stopping <-chan struct{}
		over     func(*testing.T, remoteStack, pgx.Tx)
	}{
		"the process stops": {beat: time.Hour, stopping: stopping,
			over: func(*testing.T, remoteStack, pgx.Tx) { close(stopping) }},
		"a newer stream": {beat: 100 * time.Millisecond,
			over: func(t *testing.T, r remoteStack, held pgx.Tx) {
				_, err := held.Exec(t.Context(), `UPDATE remote_streams SET stream_id = gen_random_uuid()`)
				require.NoError(t, err)
				time.Sleep(200 * time.Millisecond)
			}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRemoteStackWith(t, streaming(t, func(*pgxpool.Pool) api.RemoteStreams {
				return api.RemoteStreams{Asks: devicepg.NewAskFeed(), Changes: silent{}, Beat: one.beat, Stopping: one.stopping}
			}))
			r.send(t, r.atPC, remote.ClassKept, 1)
			held, waits := r.heldAt(t, "remote_envelopes", "ListEnvelopeNames")
			web := r.atWeb.follow(r.browser)
			web.next("list", nil)
			waits()
			one.over(t, r, held)
			require.NoError(t, held.Commit(t.Context()))
			web.ends()
		})
	}
}

func TestDeviceStream_SaysADeviceUnheardForLongIsNotConnected(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	// What a process that died leaves of the PC's stream. A stream that
	// runs would note that it is heard of at every change.
	pc := r.pc.object.ID()
	execSQL(t, r.s.pool, `INSERT INTO remote_streams (owner_grn, device_id, stream_id, open, heard_at)
		VALUES ($1, $2, gen_random_uuid(), true, now())`, r.s.adaGRN.String(), pc[:])
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	execSQL(t, r.s.pool, `UPDATE remote_streams SET heard_at = now() - interval '91 seconds'
		WHERE device_id = $1`, pc[:])
	execSQL(t, r.s.pool, `SELECT pg_notify('garam_remote', $1)`, r.s.adaGRN.String())
	var presence apigen.RemoteDevicePresence
	web.next("device", &presence)
	assert.Equal(t, pc.String(), presence.Device)
	assert.False(t, presence.Connected)
}

// An account that is closing and a password changed elsewhere end an
// open stream as they end its session.
func TestDeviceStream_EndsWithTheAccountAndThePassword(t *testing.T) {
	for name, end := range map[string]func(*testing.T, remoteStack){
		"the account closes": func(t *testing.T, r remoteStack) {
			execSQL(t, r.s.pool, `UPDATE users SET deletion_requested_at = now(), deletion_due_at = now() + interval '1 day' WHERE grn = $1`, r.s.adaGRN.String())
			execSQL(t, r.s.pool, `SELECT pg_notify('garam_remote', $1)`, r.s.adaGRN.String())
		},
		"the password changes": func(t *testing.T, r remoteStack) {
			execSQL(t, r.s.pool, `INSERT INTO password_credentials (user_grn, verifier, created_at, updated_at)
				VALUES ($1, 'held', now(), now())`, r.s.adaGRN.String())
			require.NoError(t, authnpg.NewPasswordCredentialStore(r.s.pool).Change(
				t.Context(), r.s.adaGRN, "held", "fresh", r.atPC.session()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
			_, web := r.openBoth(t)
			end(t, r)
			web.ends()
		})
	}
}

// The migration takes its tables in the order a sign-out does, so that
// neither waits for the other.
func TestMigration000244_WaitsBehindASignOut(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000244_remote_streams")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(243))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	for _, step := range []uint{244, 243} {
		signOut, err := p.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = signOut.Rollback(context.WithoutCancel(ctx)) }()
		_, err = signOut.Exec(ctx, `LOCK TABLE remote_leavings IN ROW EXCLUSIVE MODE`)
		require.NoError(t, err)
		migrated := make(chan error, 1)
		go func() { migrated <- m.Migrate(step) }()
		require.Eventually(t, func() bool {
			return countRows(t, p, `SELECT count(*) FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
				JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE NOT l.granted AND c.relname = 'remote_leavings' AND n.nspname = current_schema()`) == 1
		}, 5*time.Second, 10*time.Millisecond)
		_, err = signOut.Exec(ctx, `LOCK TABLE remote_envelopes, remote_devices IN ROW EXCLUSIVE MODE`)
		require.NoError(t, err)
		require.NoError(t, signOut.Commit(ctx))
		require.NoError(t, <-migrated)
	}
}

func TestDeviceStream_EndsWhenItsSessionLapses(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	execSQL(t, r.s.pool, `UPDATE sessions SET expires_at = now() + interval '3 seconds'
		WHERE id IN (SELECT session_id FROM remote_devices WHERE kind = 'browser')`)
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	web.ends()
}

func TestDeviceStream_EndsAsTheProcessStops(t *testing.T) {
	stopping := make(chan struct{})
	r := newRemoteStackWith(t, streaming(t, announced(t, stopping)))
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	close(stopping)
	web.ends()
}

func TestDeviceStream_ReadsAgainWhereAnAnnouncementWasLost(t *testing.T) {
	// A feed that hears nothing, so that only the beat finds what came.
	r := newRemoteStackWith(t, streaming(t, func(*pgxpool.Pool) api.RemoteStreams {
		return api.RemoteStreams{Asks: devicepg.NewAskFeed(), Changes: devicepg.NewFeed(), Beat: 200 * time.Millisecond}
	}))
	web := r.atWeb.follow(r.browser)
	web.next("list", nil)
	web.next("ready", nil)
	sent := r.send(t, r.atPC, remote.ClassKept, 1)
	var envelope apigen.RemoteEnvelope
	web.next("envelope", &envelope)
	assert.Equal(t, sent, envelope)
}

func TestDeviceStream_IsTheClaimingSessionsAlone(t *testing.T) {
	r := newRemoteStackWith(t, streaming(t, announced(t, nil)))
	path := "/v1/me/remote/devices/" + r.browser.object.ID().String() + "/stream"
	for _, who := range []person{r.atPC, r.s.another(t), r.eve} {
		assert.Contains(t, who.do(http.StatusForbidden, "GET", path, nil, nil), "remote.other_device")
	}
}
