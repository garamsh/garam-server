package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/grn"
)

// workServed is a work world whose bot holds a token, served by one
// replica of serve machine.
type workServed struct {
	workWorld
	process placedBot
	on      actor
	base    string
}

// newWorkServed places a bot, has the person post to it and serves it.
// The turn is not handed out: the bot's poll does that.
func newWorkServed(t *testing.T, name string, keys *seal.Keyring) workServed {
	t.Helper()
	w := workWorld{registrationWorld: newRegistrationWorld(t, name), t: t, log: &lockedBuffer{}}
	w.chats = chatpg.New(w.pool)
	w.docs = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.works = chatpg.NewWorks(w.docs.Scoped(seal.Conversations), slog.New(slog.DiscardHandler))
	instance := instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 1)[0]
	w.bot = declareClusterBot(t, w.registrationWorld, instance, "decl-"+name)
	on := connectedOn(t, w.pool, []grn.GRN{instance})[0]
	s := workServed{workWorld: w, on: on, process: anotherProcess(t, w.pool, on, "decl-"+name)}
	s.base = s.replica(keys)
	s.post()
	return s
}

// replica is one more serve machine over the world's database, hearing
// what is written of its turns.
func (s workServed) replica(keys *seal.Keyring) string {
	t := s.t
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	wakes := chat.NewTurnWakes()
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		_ = pglisten.Listen(ctx, s.pool, chatpg.TurnsListening(wakes))
	}()
	_, sealer := keyEncryptionKey(t)
	presented := loopbackCertificate(t)
	srv, err := cli.NewMachineServer(s.pool, cli.MachineConfig{
		Sealer: sealer, Issuer: testIssuer, Certificate: presented, ServerRoot: certificatePEM(presented),
		Delivery: briefDelivery(), Decisions: newCurrentDecisions(s.pool), TokenURL: testTokenURL,
		Logger: slog.New(slog.NewJSONHandler(s.log, nil)), TurnWakes: wakes, CoworkKeys: keys,
	})
	require.NoError(t, err)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.ServeTLS(lis, "", "") }()
	t.Cleanup(func() {
		_ = srv.Close()
		stop()
		<-heard
	})
	return "https://" + lis.Addr().String()
}

func (s workServed) post() {
	s.t.Helper()
	_, err := s.chats.Post(context.Background(), s.org, s.owner.String(), false, chat.Draft{To: s.bot.String(), Body: "ping"})
	require.NoError(s.t, err)
}

// answered is what a route answered.
type answered struct {
	status int
	body   []byte
	err    error
}

func (a answered) state(t *testing.T) machinegen.BotChatTurnState {
	t.Helper()
	require.NoError(t, a.err)
	require.Equal(t, http.StatusOK, a.status, string(a.body))
	var state machinegen.BotChatTurnState
	require.NoError(t, json.Unmarshal(a.body, &state))
	return state
}

// call sends b's request for route under its chat to base. A goroutine
// may make it.
func (s workServed) call(client *http.Client, b placedBot, base, method, route, query string, body []byte) answered {
	path := "/bots/" + url.PathEscape(b.g.String()) + "/chat" + route
	req, err := http.NewRequest(method, base+path+query, bytes.NewReader(body))
	if err != nil {
		return answered{err: err}
	}
	req.Header.Set("Authorization", "DPoP "+b.token)
	req.Header.Set("DPoP", b.key.Proof(s.t, method, string(testIssuer)+path, "", b.token))
	resp, err := client.Do(req)
	if err != nil {
		return answered{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	read, err := io.ReadAll(resp.Body)
	return answered{status: resp.StatusCode, body: read, err: err}
}

func (s workServed) send(method, route, query string, body any) answered {
	s.t.Helper()
	encoded, ok := body.([]byte)
	if !ok && body != nil {
		var err error
		encoded, err = json.Marshal(body)
		require.NoError(s.t, err)
	}
	client, _ := tokenClient(s.t)
	a := s.call(client, s.process, s.base, method, route, query, encoded)
	require.NoError(s.t, a.err)
	return a
}

// handOut polls the bot's chat, naming cursor where not empty.
func (s *workServed) handOut(cursor string) (int, machinegen.BotChatDelivery) {
	s.t.Helper()
	query := ""
	if cursor != "" {
		query = "?cursor=" + url.QueryEscape(cursor)
	}
	a := s.send(http.MethodPost, "", query, nil)
	var delivery machinegen.BotChatDelivery
	if a.status == http.StatusOK {
		require.NoError(s.t, json.Unmarshal(a.body, &delivery))
		require.NotNil(s.t, delivery.ClaimId)
		s.turn = chat.Turn{ID: delivery.Turn.Id, Cursor: *delivery.ClaimId}
	}
	return a.status, delivery
}

func (s workServed) route(of string) string { return "/turns/" + s.turn.ID + of }

// wire is a report of one running step as the contract has it, sent by a
// process whose clock is behind by behind.
func (s workServed) wire(behind time.Duration) machinegen.BotChatWorkReport {
	now := time.Now().UTC().Add(-behind)
	name, output := secret+" name", secret+" output"
	return machinegen.BotChatWorkReport{
		ClaimId: s.turn.Cursor, SentAt: now, Name: &name,
		Steps: &[]machinegen.BotChatStep{{Id: "s1", State: "running", StartedAt: now, Output: &output}},
	}
}

func (s workServed) report(r machinegen.BotChatWorkReport) answered {
	s.t.Helper()
	return s.send(http.MethodPut, s.route("/work"), "", r)
}

// hold starts a held request of the turn at base, having heard heard,
// and answers where its answer arrives. The request is held by the time
// this returns.
func (s workServed) hold(base string, heard bool) <-chan answered {
	s.t.Helper()
	client, _ := tokenClient(s.t)
	got := make(chan answered, 1)
	query := "?claim_id=" + url.QueryEscape(s.turn.Cursor) + "&watched=" + strconv.FormatBool(heard)
	go func() { got <- s.call(client, s.process, base, http.MethodGet, s.route("/watch"), query, nil) }()
	select {
	case a := <-got:
		require.Fail(s.t, "the request was answered before anything was written", "%d %s %v", a.status, a.body, a.err)
	case <-time.After(300 * time.Millisecond):
	}
	return got
}

// within is the held request's answer, which comes within limit.
func within(t *testing.T, got <-chan answered, limit time.Duration) machinegen.BotChatTurnState {
	t.Helper()
	select {
	case a := <-got:
		return a.state(t)
	case <-time.After(limit):
		require.Fail(t, "the held request was not answered")
		return machinegen.BotChatTurnState{}
	}
}

func TestChatWorkRoutes_AReportIsKeptOnGaramsClock(t *testing.T) {
	s := newWorkServed(t, "routereport", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	before := time.Now().Add(-time.Second)

	state := s.report(s.wire(time.Hour)).state(t)

	assert.Equal(t, machinegen.BotChatTurnState{}, state)
	work := s.read()
	assert.Equal(t, secret+" name", work.Name)
	require.Len(t, work.Steps, 1)
	assert.WithinRange(t, work.Steps[0].StartedAt, before, time.Now().Add(time.Second))
	assert.Empty(t, found(t, s.pool, secret+" "))
}

// Each refusal is read against the same report accepted.
func TestChatWorkRoutes_AReportIsRefused(t *testing.T) {
	s := newWorkServed(t, "routerefuse", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	good := func() machinegen.BotChatWorkReport { return s.wire(0) }
	require.Equal(t, http.StatusOK, s.report(good()).status)

	for name, change := range map[string]func(*machinegen.BotChatWorkReport){
		"a step id with a space":   func(r *machinegen.BotChatWorkReport) { (*r.Steps)[0].Id = "a b" },
		"a parent id with a slash": func(r *machinegen.BotChatWorkReport) { p := "a/b"; (*r.Steps)[0].Parent = &p },
		"a step id too long":       func(r *machinegen.BotChatWorkReport) { (*r.Steps)[0].Id = strings.Repeat("a", 129) },
		"no time of sending":       func(r *machinegen.BotChatWorkReport) { r.SentAt = time.Time{} },
		"201 steps": func(r *machinegen.BotChatWorkReport) {
			steps := make([]machinegen.BotChatStep, 201)
			for i := range steps {
				steps[i] = (*r.Steps)[0]
			}
			r.Steps = &steps
		},
	} {
		r := good()
		change(&r)
		assert.Equal(t, http.StatusBadRequest, s.report(r).status, name)
	}
	stale := good()
	stale.ClaimId = "00000000-0000-0000-0000-000000000000"
	assert.Equal(t, http.StatusConflict, s.report(stale).status)
	large := good()
	output := strings.Repeat("a", 1<<20)
	(*large.Steps)[0].Output = &output
	assert.Equal(t, http.StatusRequestEntityTooLarge, s.report(large).status)

	other := anotherProcess(t, s.pool, s.on, secondBot(t, s))
	encoded, err := json.Marshal(good())
	require.NoError(t, err)
	client, _ := tokenClient(t)
	a := s.call(client, other, s.base, http.MethodPut, s.route("/work"), "", encoded)
	require.NoError(t, a.err)
	assert.Equal(t, http.StatusNotFound, a.status, "another bot's turn")
}

// secondBot declares one more bot on the served one's record.
func secondBot(t *testing.T, s workServed) string {
	t.Helper()
	id := s.bot.Identifier + "-two"
	declareClusterBot(t, s.registrationWorld, s.on.g, id)
	return id
}

func TestChatWorkRoutes_ABotsReportsHaveABound(t *testing.T) {
	s := newWorkServed(t, "routebound", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	empty := machinegen.BotChatWorkReport{ClaimId: s.turn.Cursor, SentAt: time.Now()}
	for i := range 60 {
		require.Equal(t, http.StatusOK, s.report(empty).status, "report %d", i)
	}

	assert.Equal(t, http.StatusTooManyRequests, s.report(empty).status)
}

func TestChatWorkRoutes_AnAcknowledgedTurnsWorkStands(t *testing.T) {
	s := newWorkServed(t, "routedone", spaceKeys(t))
	status, delivery := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, http.StatusOK, s.report(s.wire(0)).status)
	status, _ = s.handOut(delivery.Cursor)
	require.Equal(t, http.StatusNoContent, status)
	execSQL(t, s.pool, `UPDATE bot_chat_steps SET output_at = now() - interval '6 days'`)
	later := s.wire(0)
	(*later.Steps)[0].State = "done"
	other := "another output"
	(*later.Steps)[0].Output = &other

	require.Equal(t, http.StatusOK, s.report(later).status)

	step := s.read().Steps[0]
	assert.Equal(t, chat.StepRunning, step.State)
	assert.Equal(t, secret+" output", *step.Output)
	assert.Equal(t, 1, count(t, s.pool, "bot_chat_steps", "output_at < now() - interval '5 days'"),
		"the seven days did not begin again")
}

// A stop written by any process reaches a request held by another
// replica.
func TestChatWorkRoutes_AHeldRequestHearsWhatIsWritten(t *testing.T) {
	s := newWorkServed(t, "routewatch", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	second := s.replica(spaceKeys(t))

	got := s.hold(second, false)
	execSQL(t, s.pool, `UPDATE bot_chat_turns SET watched_until = now() + interval '2 seconds' WHERE id = $1`, s.turn.ID)
	assert.Equal(t, machinegen.BotChatTurnState{Watched: true}, within(t, got, time.Second))

	// Nothing is written when the time it is watched runs out.
	got = s.hold(second, true)
	assert.Equal(t, machinegen.BotChatTurnState{}, within(t, got, 4*time.Second))

	got = s.hold(second, false)
	execSQL(t, s.pool, `UPDATE bot_chat_turns SET stopped_at = now() WHERE id = $1`, s.turn.ID)
	assert.Equal(t, machinegen.BotChatTurnState{Stop: true}, within(t, got, time.Second))
}

func TestChatWorkRoutes_ADeletedTurnIsGone(t *testing.T) {
	s := newWorkServed(t, "routegone", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, http.StatusOK, s.report(s.wire(0)).status)
	got := s.hold(s.base, false)

	execSQL(t, s.pool, `DELETE FROM bot_chat_turns WHERE id = $1`, s.turn.ID)

	assert.Equal(t, machinegen.BotChatTurnState{Gone: true}, within(t, got, time.Second))
	assert.Equal(t, machinegen.BotChatTurnState{Gone: true}, s.report(s.wire(0)).state(t))

	execSQL(t, s.pool, `UPDATE bot_chat_gone_turns SET gone_at = now() - interval '8 days'`)
	require.NoError(t, s.chats.ForgetGoneTurns(context.Background()))
	assert.Equal(t, http.StatusNotFound, s.report(s.wire(0)).status)
}

func TestChatWorkRoutes_ABotHoldsTwoRequestsOfAReplica(t *testing.T) {
	s := newWorkServed(t, "routeheld", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	first, second := s.hold(s.base, false), s.hold(s.base, false)

	third := s.send(http.MethodGet, s.route("/watch"), "?claim_id="+url.QueryEscape(s.turn.Cursor), nil)

	assert.Equal(t, http.StatusTooManyRequests, third.status)
	execSQL(t, s.pool, `UPDATE bot_chat_turns SET stopped_at = now() WHERE id = $1`, s.turn.ID)
	assert.True(t, within(t, first, time.Second).Stop)
	assert.True(t, within(t, second, time.Second).Stop)
}

// A stopped turn takes what is left of it for 30 seconds, and nothing
// after.
func TestChatWorkRoutes_AStoppedTurn(t *testing.T) {
	s := newWorkServed(t, "routestop", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	reply := func(claim string) int {
		body := machinegen.BotChatReplySubmission{Body: "done so far"}
		if claim != "" {
			body.ClaimId = &claim
		}
		return s.send(http.MethodPost, s.route("/reply"), "", body).status
	}
	stoppedAgo := func(seconds int) {
		execSQL(t, s.pool, `UPDATE bot_chat_turns SET stopped_at = now() - make_interval(secs => $1) WHERE id = $2`,
			seconds, s.turn.ID)
	}

	stoppedAgo(31)
	assert.Equal(t, http.StatusConflict, s.report(s.wire(0)).status)
	assert.Equal(t, http.StatusConflict, reply(s.turn.Cursor))

	stoppedAgo(5)
	assert.True(t, s.report(s.wire(0)).state(t).Stop)
	status, _ = s.handOut("")
	assert.Equal(t, http.StatusNoContent, status, "a stopped turn is not handed out again")
	stoppedAgo(5) // the poll above waited out its own 30 seconds
	assert.Equal(t, http.StatusConflict, reply("00000000-0000-0000-0000-000000000000"))
	assert.Equal(t, http.StatusCreated, reply(s.turn.Cursor))
}

// A listener given no root key keeps a work's state and times and no
// word of it.
func TestChatWorkRoutes_AListenerWithNoKeyKeepsNoWord(t *testing.T) {
	s := newWorkServed(t, "routekeyless", nil)
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)

	require.Equal(t, http.StatusOK, s.report(s.wire(0)).status)

	work := s.read()
	assert.Empty(t, work.Name)
	require.Len(t, work.Steps, 1)
	assert.Equal(t, chat.StepRunning, work.Steps[0].State)
	assert.Nil(t, work.Steps[0].Output)
	assert.Empty(t, found(t, s.pool, secret+" "))
}

// The rows that only remember a dropped step have a bound, and go when
// the turn ends.
func TestChatWork_DroppedStepsHaveABoundAndGoWithTheTurnsEnd(t *testing.T) {
	w := newWorkWorld(t, "workdropped")
	at := time.Now().UTC()
	next := 0
	for range 7 {
		r := chat.WorkReport{Claim: w.turn.Cursor}
		for range chat.WorkSteps {
			next++
			r.Steps = append(r.Steps, chat.Step{ID: "s" + strconv.Itoa(next), State: chat.StepDone, StartedAt: at})
		}
		w.tell(r)
	}
	require.Equal(t, chat.WorkDroppedSteps, count(t, w.pool, "bot_chat_steps", "dropped"))
	require.Equal(t, chat.WorkSteps, count(t, w.pool, "bot_chat_steps", "NOT dropped"))

	execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now() WHERE id = $1`, w.turn.ID)

	assert.Zero(t, count(t, w.pool, "bot_chat_steps", "dropped"))
	assert.Equal(t, chat.WorkSteps, count(t, w.pool, "bot_chat_steps", "true"))
	assert.Equal(t, next, w.read().StepCount)
}

// A step's words hold only what draws, and a command and an output show
// their direction controls as marks of as many bytes.
func TestChatWork_DirectionControlsAreShownAsMarks(t *testing.T) {
	w := newWorkWorld(t, "workmarks")
	r := w.report()
	output := "a‮b؜c"
	r.Steps[0].Output = &output
	r.Steps[0].Words.Command = "rm‮ x\ny"
	r.Steps[0].Words.Label = "a​b\n‮c"
	r.Steps[0].Words.Subject = "x  y‏"

	w.tell(r)

	step := w.read().Steps[0]
	assert.Equal(t, "a�b·c", *step.Output)
	assert.Len(t, *step.Output, len(output))
	assert.Equal(t, "rm� x\ny", step.Words.Command)
	assert.Equal(t, "ab c", step.Words.Label)
	assert.Equal(t, "x  y", step.Words.Subject)
}

// A report's words are in no answer and no line of the request log,
// whatever the report is answered.
func TestChatWorkRoutes_AReportsWordsAreInNoAnswerAndNoLog(t *testing.T) {
	s := newWorkServed(t, "routewords", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	encoded := func(change func(*machinegen.BotChatWorkReport)) []byte {
		r := s.wire(0)
		change(&r)
		raw, err := json.Marshal(r)
		require.NoError(t, err)
		return raw
	}
	unchanged := func(*machinegen.BotChatWorkReport) {}
	sent := s.wire(0).SentAt.Format(time.RFC3339Nano)

	for _, c := range []struct {
		status int
		body   []byte
	}{
		{http.StatusOK, encoded(unchanged)},
		{http.StatusBadRequest, encoded(func(r *machinegen.BotChatWorkReport) { (*r.Steps)[0].State = "asleep" })},
		// A time that holds a word is a decoder's to quote.
		{http.StatusBadRequest, []byte(`{"claim_id":"` + s.turn.Cursor + `","sentAt":"` + secret + ` name"}`)},
		{http.StatusBadRequest, []byte(`{"claim_id":"` + s.turn.Cursor + `","sentAt":"` + sent + `","newsAt":"` + secret + ` name"}`)},
		{http.StatusConflict, encoded(func(r *machinegen.BotChatWorkReport) { r.ClaimId = "00000000-0000-0000-0000-000000000000" })},
		{http.StatusRequestEntityTooLarge, encoded(func(r *machinegen.BotChatWorkReport) {
			long := strings.Repeat(secret+" name ", 1<<17)
			r.Name = &long
		})},
	} {
		a := s.send(http.MethodPut, s.route("/work"), "", c.body)

		assert.Equal(t, c.status, a.status, string(a.body))
		assert.NotContains(t, string(a.body), secret)
	}

	assert.Contains(t, s.log.String(), `"status":413`, "the log holds the requests")
	assert.NotContains(t, s.log.String(), secret)
}

// A moved time keeps a year an answer can write.
func TestChatWorkRoutes_AMovedTimeStaysWritable(t *testing.T) {
	s := newWorkServed(t, "routetimes", spaceKeys(t))
	status, _ := s.handOut("")
	require.Equal(t, http.StatusOK, status)

	for _, c := range []struct{ sentAt, startedAt time.Time }{
		{time.Now().Add(time.Hour), time.Date(0, time.January, 1, 0, 0, 0, 0, time.UTC)},
		{time.Date(2, time.January, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)},
	} {
		r := s.wire(0)
		r.SentAt, (*r.Steps)[0].StartedAt = c.sentAt.UTC(), c.startedAt
		require.Equal(t, http.StatusOK, s.report(r).status)

		work := s.read()
		require.Len(t, work.Steps, 1)
		_, err := json.Marshal(work.Steps[0].StartedAt.UTC())
		assert.NoError(t, err, c.startedAt.String())
	}
}
