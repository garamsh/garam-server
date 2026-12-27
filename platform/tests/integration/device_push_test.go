package integration_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// woken is a push service that records what it was asked, and answers
// what answer says.
type woken struct {
	mu     sync.Mutex
	asked  []device.PushToken
	answer func() error
}

func (w *woken) Push(_ context.Context, to device.PushToken) error {
	w.mu.Lock()
	w.asked = append(w.asked, to)
	w.mu.Unlock()
	if w.answer != nil {
		return w.answer()
	}
	return nil
}

// pushed is a talk whose phone a session claimed and registered at.
type pushed struct {
	talk
	session  string
	apple    *woken
	services map[device.Platform]device.Pusher
}

const phoneToken = "0123abcd"

func newPushed(t *testing.T) pushed {
	t.Helper()
	w := pushed{talk: newTalk(t), apple: &woken{}}
	w.services = map[device.Platform]device.Pusher{device.PlatformIOS: w.apple}
	w.session = signedIn(t, w.pool, w.ada)
	_, err := w.service.Claim(t.Context(), w.ada,
		device.Claimant{Session: w.session, App: true}, w.phone.claim(t, w.session))
	require.NoError(t, err)
	w.register(t, phoneToken)
	return w
}

func (w pushed) register(t *testing.T, token string) {
	t.Helper()
	require.NoError(t, w.service.RegisterPush(t.Context(), w.ada, w.session, w.phone.object.ID(),
		device.PushToken{Platform: device.PlatformIOS, Token: token, Language: "ko"}))
}

// wake asks on behalf of from, with the bound between two pushes passed,
// and answers how many pushes were sent for it.
func (w pushed) wake(t *testing.T, from remoteDevice) int {
	t.Helper()
	execSQL(t, w.pool, `UPDATE remote_push_tokens SET asked_at = asked_at - interval '30 seconds'`)
	return w.wakeAtOnce(t, from)
}

func (w pushed) wakeAtOnce(t *testing.T, from remoteDevice) int {
	t.Helper()
	before := len(w.apple.asked)
	require.NoError(t, w.service.Wake(t.Context(), w.ada, from.object.ID(), w.phone.object.ID(), w.services))
	return len(w.apple.asked) - before
}

func (w pushed) kept(t *testing.T) int {
	t.Helper()
	return countRows(t, w.pool, `SELECT count(*) FROM remote_push_tokens WHERE token IS NOT NULL`)
}

func TestDevicePush_ATokenIsThePhonesOwnSessionsToGive(t *testing.T) {
	w := newPushed(t)
	ctx := t.Context()
	phone, pc := w.phone.object.ID(), w.pc.object.ID()
	to := device.PushToken{Platform: device.PlatformAndroid, Token: "another", Language: "en"}
	other := signedIn(t, w.pool, w.ada)
	atPC := signedIn(t, w.pool, w.ada)
	_, err := w.service.Claim(ctx, w.ada, device.Claimant{Session: atPC, App: true}, w.pc.claim(t, atPC))
	require.NoError(t, err)

	require.Error(t, w.service.RegisterPush(ctx, w.ada, other, phone, to), "a session that claimed nothing")
	require.Error(t, w.service.RegisterPush(ctx, w.ada, atPC, phone, to), "another device's session")
	require.Error(t, w.service.RegisterPush(ctx, w.bob, w.session, phone, to), "another person")
	require.Error(t, w.service.DropPush(ctx, w.ada, atPC, phone))
	require.Error(t, w.service.DropPush(ctx, w.ada, other, phone))
	require.ErrorIs(t, w.service.RegisterPush(ctx, w.ada, atPC, pc, to), device.ErrPushRefused, "a PC")
	for name, refused := range map[string]device.PushToken{
		"no token":     {Platform: to.Platform, Language: "en"},
		"a space":      {Platform: to.Platform, Token: "a b", Language: "en"},
		"a line break": {Platform: to.Platform, Token: "a\nb", Language: "en"},
		"not ASCII":    {Platform: to.Platform, Token: "가", Language: "en"},
		"too long":     {Platform: to.Platform, Token: strings.Repeat("a", 4097), Language: "en"},
		"a platform":   {Platform: "web", Token: "a", Language: "en"},
		"a language":   {Platform: to.Platform, Token: "a", Language: "fr"},
	} {
		require.ErrorIs(t, w.service.RegisterPush(ctx, w.ada, w.session, phone, refused), device.ErrPushRefused, name)
	}
	require.Equal(t, 1, w.wakeAtOnce(t, w.pc))
	assert.Equal(t, phoneToken, w.apple.asked[0].Token, "nothing refused replaced it")
	assert.Equal(t, "새 메시지", w.apple.asked[0].Sentence())

	w.register(t, "4567")
	assert.Equal(t, 1, w.kept(t), "one to a phone")
	require.Equal(t, 1, w.wake(t, w.pc))
	assert.Equal(t, "4567", w.apple.asked[1].Token)
	require.NoError(t, w.service.DropPush(ctx, w.ada, w.session, phone))
	assert.Zero(t, w.kept(t))
	assert.Zero(t, w.wake(t, w.pc))
}

func TestDevicePush_APhoneIsWokenOnlyWhereItIsToBe(t *testing.T) {
	w := newPushed(t)
	ctx := t.Context()
	assert.Zero(t, w.wake(t, w.phone), "no host asked")
	assert.Zero(t, w.wake(t, newRemoteDevice(t, w.ada, remote.KindPC, remote.RoleBoth)), "no listed device asked")

	require.NoError(t, w.service.Wake(ctx, w.bob, w.pc.object.ID(), w.phone.object.ID(), w.services))
	require.NoError(t, w.service.Wake(ctx, w.ada, w.pc.object.ID(), w.phone.object.ID(),
		map[device.Platform]device.Pusher{device.PlatformAndroid: w.apple}), "no service of its platform")
	require.NoError(t, w.service.Wake(ctx, w.ada, w.pc.object.ID(), w.phone.object.ID(), nil))
	assert.Empty(t, w.apple.asked)

	stream, err := w.service.OpenStream(ctx, w.ada, w.phone.object.ID())
	require.NoError(t, err)
	assert.Zero(t, w.wake(t, w.pc), "it is connected")
	execSQL(t, w.pool, `UPDATE remote_streams SET heard_at = now() - interval '2 minutes'`)
	assert.Equal(t, 1, w.wake(t, w.pc), "its stream was not heard of")
	require.NoError(t, w.service.CloseStream(ctx, w.ada, w.phone.object.ID(), stream))
	assert.Equal(t, 1, w.wake(t, w.pc))

	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = now(), deletion_due_at = now() + interval '1 day'
		WHERE grn = $1`, w.ada.String())
	assert.Zero(t, w.wake(t, w.pc), "a person on the way out")
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = NULL, deletion_due_at = NULL`)
	execSQL(t, w.pool, `UPDATE sessions SET expires_at = now() - interval '1 second', refresh_expires_at = NULL`)
	assert.Zero(t, w.wake(t, w.pc), "its sign-in is over")
}

func TestDevicePush_AHostThatWasRemovedWakesNothing(t *testing.T) {
	w := newPushed(t)
	removes, err := w.list.SignRemove(w.pc.object.ID(), 1_800_000_000_002, w.pc.object.ID(), w.pc.approval)
	require.NoError(t, err)
	require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), removes))
	assert.Zero(t, w.wake(t, w.pc))
}

func TestDevicePush_PushesAskedCloseTogetherAreOneAndADayHasSoMany(t *testing.T) {
	w := newPushed(t)
	assert.Equal(t, 1, w.wakeAtOnce(t, w.pc))
	assert.Zero(t, w.wakeAtOnce(t, w.pc))
	execSQL(t, w.pool, `UPDATE remote_push_tokens SET asked_at = now() - interval '25 seconds'`)
	assert.Zero(t, w.wakeAtOnce(t, w.pc))
	assert.Equal(t, 1, w.wake(t, w.pc))

	execSQL(t, w.pool, `UPDATE remote_push_tokens SET asked_that_day = 199`)
	assert.Equal(t, 1, w.wake(t, w.pc))
	assert.Zero(t, w.wake(t, w.pc), "the day's last was sent")
	w.register(t, "4567")
	assert.Zero(t, w.wake(t, w.pc), "a registration keeps the count")
	execSQL(t, w.pool, `UPDATE remote_push_tokens SET day = current_date - 1`)
	assert.Equal(t, 1, w.wake(t, w.pc))
}

func TestDevicePush_AsksThatMeetAreOnePush(t *testing.T) {
	w := newPushed(t)
	var asks sync.WaitGroup
	for range 32 {
		asks.Go(func() {
			assert.NoError(t, w.service.Wake(t.Context(), w.ada, w.pc.object.ID(), w.phone.object.ID(), w.services))
		})
	}
	asks.Wait()
	assert.Len(t, w.apple.asked, 1)
}

func TestDevicePush_ATokenGoesWithWhatMadeItTheDevices(t *testing.T) {
	for name, gone := range map[string]func(*testing.T, pushed){
		"a removal": func(t *testing.T, w pushed) {
			removes, err := w.list.SignRemove(w.phone.object.ID(), 1_800_000_000_002, w.pc.object.ID(), w.pc.approval)
			require.NoError(t, err)
			require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), removes))
		},
		"a sign-out": func(t *testing.T, w pushed) {
			execSQL(t, w.pool, `DELETE FROM sessions WHERE id = $1`, w.session)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPushed(t)
			require.Equal(t, 1, w.kept(t))
			gone(t, w)
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM remote_push_tokens`))
			assert.Zero(t, w.wake(t, w.pc))
		})
	}
}

func TestDevicePush_ATokenItsServiceKnowsNoMoreIsForgotten(t *testing.T) {
	w := newPushed(t)
	for name, err := range map[string]error{"later": device.ErrPushLater, "declined": device.ErrPushDeclined} {
		w.apple.answer = func() error { return err }
		execSQL(t, w.pool, `UPDATE remote_push_tokens SET asked_at = NULL`)
		got := w.service.Wake(t.Context(), w.ada, w.pc.object.ID(), w.phone.object.ID(), w.services)
		require.ErrorIs(t, got, err, name)
		require.Equal(t, 1, w.kept(t), name)
	}
	w.apple.answer = func() error { return device.ErrPushGone }
	assert.Equal(t, 1, w.wake(t, w.pc))
	assert.Zero(t, w.kept(t))

	// A registration made while the push was on its way stays.
	w.register(t, phoneToken)
	w.apple.answer = func() error {
		w.register(t, "4567")
		return device.ErrPushGone
	}
	assert.Equal(t, 1, w.wake(t, w.pc))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_push_tokens WHERE token = '4567'`))
}

func TestDevicePush_AnAskWaitsForNoPushService(t *testing.T) {
	w := newPushed(t)
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	w.apple.answer = func() error {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		return device.ErrPushLater
	}
	reported := make(chan error, 1)
	// Asks still held when the waker ends fail, and no one waits for those.
	waker := device.NewWaker(w.service, w.services, func(err error) {
		select {
		case reported <- err:
		default:
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan struct{})
	go func() { waker.Run(ctx); close(ran) }()

	waker.Ask(w.ada, w.pc.object.ID(), w.phone.object.ID())
	<-entered
	waker.Ask(w.ada, w.pc.object.ID(), w.phone.object.ID())

	// Nothing takes from a waker that does not run, so its room fills.
	full := device.NewWaker(w.service, w.services, nil)
	returned := make(chan struct{})
	go func() {
		for range 5000 {
			full.Ask(w.ada, w.pc.object.ID(), w.phone.object.ID())
		}
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Error("an ask with no room is to be dropped")
	}
	close(release)
	require.ErrorIs(t, <-reported, device.ErrPushLater)
	cancel()
	<-ran
	assert.Len(t, w.apple.asked, 1, "the rest were that push")
}

func TestDevicePush_ATokenTakenAwayAndGivenAgainKeepsTheBounds(t *testing.T) {
	w := newPushed(t)
	again := func() {
		require.NoError(t, w.service.DropPush(t.Context(), w.ada, w.session, w.phone.object.ID()))
		w.register(t, phoneToken)
	}
	require.Equal(t, 1, w.wakeAtOnce(t, w.pc))
	again()
	assert.Zero(t, w.wakeAtOnce(t, w.pc), "the 30 seconds stand")
	execSQL(t, w.pool, `UPDATE remote_push_tokens SET asked_that_day = 200`)
	again()
	assert.Zero(t, w.wake(t, w.pc), "the day's count stands")
}

// secondPhone is a phone of another account, registered with token.
func secondPhone(t *testing.T, w pushed) (remoteDevice, func(string) error) {
	t.Helper()
	pc := newRemoteDevice(t, w.bob, remote.KindPC, remote.RoleBoth)
	phone := newRemoteDevice(t, w.bob, remote.KindPhone, remote.RoleViewer)
	list, first := beganBy(t, pc)
	require.NoError(t, w.service.BeginList(t.Context(), w.bob, first, nil, ""))
	require.NoError(t, w.service.Append(t.Context(), w.bob, list.ID(), addedBy(t, list, pc, phone)))
	session := signedIn(t, w.pool, w.bob)
	_, err := w.service.Claim(t.Context(), w.bob, device.Claimant{Session: session, App: true}, phone.claim(t, session))
	require.NoError(t, err)
	return phone, func(token string) error {
		return w.service.RegisterPush(t.Context(), w.bob, session, phone.object.ID(),
			device.PushToken{Platform: device.PlatformIOS, Token: token, Language: "en"})
	}
}

func TestDevicePush_ATokenIsOnePhones(t *testing.T) {
	w := newPushed(t)
	_, register := secondPhone(t, w)
	holders := func() int {
		return countRows(t, w.pool, `SELECT count(*) FROM remote_push_tokens WHERE token = $1`, phoneToken)
	}
	require.NoError(t, register(phoneToken))
	assert.Equal(t, 1, holders())
	assert.Zero(t, w.wake(t, w.pc), "the newest registration took it")
	w.register(t, phoneToken)
	assert.Equal(t, 1, holders())
	assert.Equal(t, 1, w.wake(t, w.pc))

	// Two that register one token at once, and two that trade tokens.
	mine := func(token string) error {
		return w.service.RegisterPush(t.Context(), w.ada, w.session, w.phone.object.ID(),
			device.PushToken{Platform: device.PlatformIOS, Token: token, Language: "ko"})
	}
	var both sync.WaitGroup
	for i, side := range []func(string) error{mine, register} {
		both.Go(func() {
			for round := range 100 {
				assert.NoError(t, side([]string{phoneToken, "4567"}[(round+i)%2]))
			}
		})
	}
	both.Wait()
	assert.LessOrEqual(t, holders(), 1)
}

func TestDevicePush_AnAskWithinTheBoundIsSentWhenItHasPassed(t *testing.T) {
	w := newPushed(t)
	ctx := t.Context()
	session := signedIn(t, w.pool, w.ada)
	_, err := w.service.Claim(ctx, w.ada, device.Claimant{Session: session, App: true}, w.pc.claim(t, session))
	require.NoError(t, err)
	from, to := w.pc.object.ID(), w.phone.object.ID()

	waits, err := w.service.StillWaits(ctx, w.ada, []remote.Hash{from}, to)
	require.NoError(t, err)
	assert.False(t, waits)
	require.NoError(t, w.service.Send(ctx, w.ada, session, from, w.seal(t, w.pc, w.phone, remote.ClassKept, 1), false))
	waits, err = w.service.StillWaits(ctx, w.ada, []remote.Hash{from}, to)
	require.NoError(t, err)
	assert.True(t, waits)

	wait, err := w.service.PushWait(ctx, w.ada, to)
	require.NoError(t, err)
	assert.Zero(t, wait)
	execSQL(t, w.pool, `UPDATE remote_push_tokens SET asked_at = now() - interval '28 seconds'`)
	wait, err = w.service.PushWait(ctx, w.ada, to)
	require.NoError(t, err)
	assert.Greater(t, wait, time.Duration(0))
	assert.LessOrEqual(t, wait, 2*time.Second)

	waker := device.NewWaker(w.service, w.services, func(err error) { t.Error(err) })
	running, end := context.WithCancel(ctx)
	ran := make(chan struct{})
	go func() { waker.Run(running); close(ran) }()
	defer func() { end(); <-ran }()
	waker.Ask(w.ada, from, to)
	assert.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM remote_push_tokens WHERE asked_that_day = 1`) == 1
	}, 10*time.Second, 100*time.Millisecond)
}

// asks records what the routes asked to be woken.
type asks struct{ named []string }

func (a *asks) Ask(_ grn.GRN, from, to remote.Hash) {
	a.named = append(a.named, from.String()+" "+to.String())
}

func TestDevicePush_AnEnvelopeAsksOnlyWhereItSaysSo(t *testing.T) {
	asked := &asks{}
	r := newRemoteStackWith(t, func(p *pgxpool.Pool, srv *api.Server) {
		srv.WithRemoteDevices(device.NewService(devicepg.New(p), time.Now), api.RemoteStreams{}).WithRemoteWakes(asked)
	})
	w := talk{ada: r.s.adaGRN, list: r.list}
	yes, no := true, false
	for i, wake := range []*bool{nil, &no, &yes} {
		body := wireEnvelope(w.seal(t, r.pc, r.browser, remote.ClassKept, int64(i+1)))
		body.Wake = wake
		r.atPC.do(http.StatusCreated, "POST", "/v1/me/remote/envelopes", body, nil)
	}
	refused := wireEnvelope(w.seal(t, r.pc, r.browser, remote.ClassKept, 9))
	refused.Wake = &yes
	r.atWeb.do(http.StatusBadRequest, "POST", "/v1/me/remote/envelopes", refused, nil)
	assert.Equal(t, []string{r.pc.object.ID().String() + " " + r.browser.object.ID().String()}, asked.named)
}

func TestDevicePush_TheRoutesAreThePhonesSessions(t *testing.T) {
	r := newRemoteStack(t)
	phone := newRemoteDevice(t, r.s.adaGRN, remote.KindPhone, remote.RoleViewer)
	adds := addedBy(t, r.list, r.pc, phone)
	var head apigen.RemoteList
	r.atPC.do(http.StatusCreated, "POST", r.entries(), wireDocument(adds), &head)
	require.NoError(t, r.list.Take(adds))
	atPhone, _ := r.s.app(t)
	atPhone.claim(phone)
	of := func(d remoteDevice) string { return "/v1/me/remote/devices/" + d.object.ID().String() + "/push-token" }
	const secret = "0123abcdsecret"
	body := apigen.RemotePushToken{Platform: "android", Token: secret, Language: "en"}
	kept := `SELECT count(*) FROM remote_push_tokens`

	atPhone.do(http.StatusNoContent, "PUT", of(phone), body, nil)
	assert.Equal(t, 1, countRows(t, r.s.pool, kept))
	for name, try := range map[string]struct {
		who  person
		path string
		want int
		code string
	}{
		"another session":  {r.atPC, of(phone), http.StatusForbidden, "remote.other_device"},
		"another device's": {atPhone, of(r.pc), http.StatusForbidden, "remote.other_device"},
		"a PC":             {r.atPC, of(r.pc), http.StatusBadRequest, "remote.push"},
		"a browser":        {r.atWeb, of(r.browser), http.StatusBadRequest, "remote.push"},
	} {
		got := try.who.do(try.want, "PUT", try.path, body, nil)
		assert.Contains(t, got, try.code, name)
		assert.NotContains(t, got, secret, name)
	}
	bad := body
	bad.Platform = "web"
	got := atPhone.do(http.StatusBadRequest, "PUT", of(phone), bad, nil)
	assert.Contains(t, got, "remote.push")
	assert.NotContains(t, got, secret)
	assert.Contains(t, r.atPC.do(http.StatusBadRequest, "DELETE", of(r.pc), nil, nil), "remote.push")
	r.eve.do(http.StatusForbidden, "DELETE", of(phone), nil, nil)
	r.atPC.do(http.StatusForbidden, "DELETE", of(phone), nil, nil)
	assert.Equal(t, 1, countRows(t, r.s.pool, kept))
	atPhone.do(http.StatusNoContent, "DELETE", of(phone), nil, nil)
	atPhone.do(http.StatusNoContent, "DELETE", of(phone), nil, nil)
	assert.Zero(t, countRows(t, r.s.pool, kept+` WHERE token IS NOT NULL`))
}
