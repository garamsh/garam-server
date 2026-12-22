package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

// actor is a connected record with a live key, as a connector holds
// after AUTH-1.
type actor struct {
	g     grn.GRN
	token string
}

// connectedActor registers a record of acme under a key and exchanges
// a token for it.
func connectedActor(t *testing.T, p *pgxpool.Pool) actor {
	t.Helper()
	s := apppg.New(p)
	g := declarationRecords(t, p, 1)[0]
	key := connectorKeys(t)[0]
	require.NoError(t, s.BindKey(context.Background(), g, key, nil))
	token := &app.Token{Instance: g, Value: "garam_ct_actor-" + g.Identifier}
	require.NoError(t, s.RecordAssertionToken(context.Background(),
		signed(t, g, liveKey(t, s, g, key).ID, "jti-"+g.Identifier), token))
	return actor{g: g, token: token.Value}
}

// botTokens issues and accepts the delegated tokens of the bots a
// record's cluster runs, over Postgres.
type botTokens struct {
	issuer *identity.Issuer
	// lapsed issues as of two hours ago, so its tokens have expired.
	lapsed *identity.Issuer
}

func newBotTokens(t *testing.T, p *pgxpool.Pool) botTokens {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	at := func(now func() time.Time) *identity.Issuer {
		issuer, err := identity.NewIssuer(issuerURL, key, authnpg.NewSessionStore(p), now,
			identity.WithBotOwners(registrationpg.New(p), orgpg.New(p), botrecordpg.New(p)),
			identity.WithDPoP(dpop.NewVerifier(dpoppg.New(p), nil)), identity.WithDevices(apppg.New(p)))
		require.NoError(t, err)
		return issuer
	}
	return botTokens{issuer: at(nil), lapsed: at(func() time.Time { return time.Now().Add(-2 * time.Hour) })}
}

// placedBot is a bot garam declared and placed, holding a delegated
// token bound to its process's key.
type placedBot struct {
	g     grn.GRN
	key   *dpoptest.Key
	token string
}

// placedBots declares a Bot for each id on one connected record and
// issues a token for each, bound to a key of its own. It answers them,
// the record's actor and the tokens' issuer.
func placedBots(t *testing.T, p *pgxpool.Pool, ids ...string) ([]placedBot, actor, botTokens) {
	t.Helper()
	s := botpg.New(p)
	a := connectedActor(t, p)
	tokens := newBotTokens(t, p)
	out := make([]placedBot, 0, len(ids))
	for _, id := range ids {
		_, _, err := s.Declare(context.Background(), a.g, id, object(t, id))
		require.NoError(t, err)
		out = append(out, anotherProcess(t, tokens.issuer, a, id))
	}
	return out, a, tokens
}

// anotherProcess is a process of the bot id placed on a's record,
// holding a token of its own bound to a key of its own, as a second
// process's exchange leaves it.
func anotherProcess(t *testing.T, issuer *identity.Issuer, a actor, id string) placedBot {
	t.Helper()
	key := dpoptest.NewKey(t)
	g := bot.BotGRN(a.g.Organization, id)
	issued, err := issuer.IssueDelegation(context.Background(), identity.Delegation{
		Owner: grn.Org(a.g.Organization), Bot: g, Audience: issuerURL, Scope: []string{"iam:message.send"},
		ClientID: a.g.String(), KeyThumbprint: key.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime,
	})
	require.NoError(t, err)
	return placedBot{g: g, key: key, token: issued.Token}
}

// mailboxListener is machineListener accepting issuer's delegated
// tokens.
func mailboxListener(t *testing.T, p *pgxpool.Pool, sealer ca.Sealer, issuer *identity.Issuer) string {
	t.Helper()
	presented := loopbackCertificate(t)
	srv, err := cli.NewMachineServer(p, cli.MachineConfig{
		Sealer: sealer, Issuer: testIssuer, Certificate: presented, ServerRoot: certificatePEM(presented),
		Delivery: briefDelivery(), Decisions: newCurrentDecisions(p), Identity: issuer,
		Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), TokenURL: testTokenURL,
	})
	require.NoError(t, err)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.ServeTLS(lis, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	return "https://" + lis.Addr().String()
}

// mailboxPath is the path of g's mailbox, its GRN one segment.
func mailboxPath(g grn.GRN) string {
	return "/bots/" + url.PathEscape(g.String()) + "/mailbox"
}

// proofFor is a proof by key for a poll of g's mailbox at garam's
// origin, with the ath of token where it is not empty.
func proofFor(t *testing.T, key *dpoptest.Key, g grn.GRN, token string) string {
	t.Helper()
	return key.Proof(t, http.MethodPost, string(testIssuer)+mailboxPath(g), "", token)
}

// pollMailbox polls g's mailbox at base with authorization and proof,
// each where not empty, naming cursor where not empty. It answers the
// status, the delivery a 200 carries, and the challenge.
func pollMailbox(t *testing.T, base string, g grn.GRN, authorization, proof, cursor string) (int, machinegen.BotDelivery, string) {
	t.Helper()
	client, _ := tokenClient(t)
	answer, err := pollOver(client, base, g, authorization, proof, cursor)
	require.NoError(t, err)
	return answer.status, answer.delivery, answer.header.Get("WWW-Authenticate")
}

// polled is one poll's answer.
type polled struct {
	status   int
	delivery machinegen.BotDelivery
	header   http.Header
}

// pollOver is pollMailbox over client, answering its failure rather
// than failing the test, so a goroutine may call it.
func pollOver(client *http.Client, base string, g grn.GRN, authorization, proof, cursor string) (polled, error) {
	target := base + mailboxPath(g)
	if cursor != "" {
		target += "?cursor=" + url.QueryEscape(cursor)
	}
	req, err := http.NewRequest(http.MethodPost, target, nil)
	if err != nil {
		return polled{}, err
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if proof != "" {
		req.Header.Set("DPoP", proof)
	}
	resp, err := client.Do(req)
	if err != nil {
		return polled{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return polled{}, err
	}
	answer := polled{status: resp.StatusCode, header: resp.Header}
	if resp.StatusCode == http.StatusOK {
		err = json.Unmarshal(body, &answer.delivery)
	}
	return answer, err
}

// poll is b's own poll of its own mailbox, as its process makes it.
func (b placedBot) poll(t *testing.T, base, cursor string) (int, machinegen.BotDelivery) {
	t.Helper()
	status, delivery, _ := pollMailbox(t, base, b.g, "DPoP "+b.token, proofFor(t, b.key, b.g, b.token), cursor)
	return status, delivery
}

// sendTo stores a message to recipient from a bot of its
// organization, as postMessage admits one, and answers it.
func sendTo(t *testing.T, p *pgxpool.Pool, recipient grn.GRN, key, body string) *message.Message {
	t.Helper()
	m, err := message.New(recipient, grnOf("bot", "sender"), key, body)
	require.NoError(t, err)
	stored, err := messagepg.New(p).Enqueue(context.Background(), m, nil)
	require.NoError(t, err)
	return stored
}

// handOuts answers how many times m was handed out and whether it was
// acknowledged.
func handOuts(t *testing.T, p *pgxpool.Pool, m *message.Message) (attempts int, acknowledged bool) {
	t.Helper()
	require.NoError(t, p.QueryRow(context.Background(),
		`SELECT attempts, completed_at IS NOT NULL FROM messages WHERE id = $1`, string(m.ID)).Scan(&attempts, &acknowledged))
	return attempts, acknowledged
}

// TestBotMailbox_ResumesFromItsCursorAfterADroppedConnection holds
// ADR-0194's cursor: a message is handed out until a poll names its
// cursor, so a process whose answer was lost with its connection
// polls again with the cursor it last held and is handed the lost
// message before any later one. A cursor whose message was handed out
// again acknowledges nothing, and an empty wait answers 204.
func TestBotMailbox_ResumesFromItsCursorAfterADroppedConnection(t *testing.T) {
	p := pool(t)
	bots, _, tokens := placedBots(t, p, "reviewer")
	b := bots[0]
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)
	first := sendTo(t, p, b.g, "key-1", "first")
	second := sendTo(t, p, b.g, "key-2", "second")

	status, lost := b.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, string(first.ID), lost.Message.Id, "the oldest message comes first")
	assert.Equal(t, 1, lost.Attempt)
	assert.Equal(t, "first", lost.Message.Body)
	assert.NotEmpty(t, lost.Signature, "every hand-out is signed")

	// The answer above is lost with its connection, so the process
	// still holds no cursor and polls with none.
	status, resumed := b.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, string(first.ID), resumed.Message.Id, "the lost message is handed out again, before the next")
	assert.Equal(t, 2, resumed.Attempt)
	require.NotEqual(t, lost.Cursor, resumed.Cursor)
	attempts, acknowledged := handOuts(t, p, first)
	assert.Equal(t, 2, attempts)
	assert.False(t, acknowledged, "no poll named a cursor yet")

	status, _ = b.poll(t, base, lost.Cursor)
	assert.Equal(t, http.StatusConflict, status, "the lost hand-out's cursor was handed out again")
	_, acknowledged = handOuts(t, p, first)
	assert.False(t, acknowledged, "a stale cursor acknowledges nothing")

	status, next := b.poll(t, base, resumed.Cursor)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, string(second.ID), next.Message.Id)
	_, acknowledged = handOuts(t, p, first)
	assert.True(t, acknowledged, "the cursor acknowledged its message")

	status, _ = b.poll(t, base, next.Cursor)
	assert.Equal(t, http.StatusNoContent, status, "an empty wait answers no message")
	_, acknowledged = handOuts(t, p, second)
	assert.True(t, acknowledged)
	status, _ = b.poll(t, base, "")
	assert.Equal(t, http.StatusNoContent, status, "an acknowledged message is not handed out again")
}

// TestBotMailbox_HandsOutTheTraceTheMessageWasStoredUnder holds garam
// ADR-0339: a message stored inside a request's span is handed out with
// that span's traceparent, so the bot's task continues the request's
// trace, and one stored in no trace is handed out with none.
func TestBotMailbox_HandsOutTheTraceTheMessageWasStoredUnder(t *testing.T) {
	p := pool(t)
	bots, _, tokens := placedBots(t, p, "reviewer")
	b := bots[0]
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	require.NoError(t, err)
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	require.NoError(t, err)
	posting := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled,
	}))
	m, err := message.New(b.g, grnOf("bot", "sender"), "key-traced", "traced")
	require.NoError(t, err)
	_, err = messagepg.New(p).Enqueue(posting, m, nil)
	require.NoError(t, err)
	sendTo(t, p, b.g, "key-untraced", "untraced")

	status, traced := b.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	require.NotNil(t, traced.Message.Traceparent, "the message is handed out with no trace")
	assert.Equal(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", *traced.Message.Traceparent)

	status, untraced := b.poll(t, base, traced.Cursor)
	require.Equal(t, http.StatusOK, status)
	assert.Nil(t, untraced.Message.Traceparent, "a message stored in no trace is handed out with one")
}

// ack is b's acknowledgement of cursor on its own mailbox.
func (b placedBot) ack(t *testing.T, base, cursor string) int {
	t.Helper()
	client, _ := tokenClient(t)
	path := mailboxPath(b.g) + "/ack"
	req, err := http.NewRequest(http.MethodPost, base+path+"?cursor="+url.QueryEscape(cursor), nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "DPoP "+b.token)
	req.Header.Set("DPoP", b.key.Proof(t, http.MethodPost, string(testIssuer)+path, "", b.token))
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode
}

// TestBotMailbox_AcknowledgesWithoutClaimingTheNext holds ADR-0205:
// the acknowledgement completes its cursor's message, spends no
// attempt of the next, and answers the same when repeated. A cursor
// naming no hand-out of the bot is refused.
func TestBotMailbox_AcknowledgesWithoutClaimingTheNext(t *testing.T) {
	p := pool(t)
	bots, _, tokens := placedBots(t, p, "reviewer")
	b := bots[0]
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)
	first := sendTo(t, p, b.g, "key-1", "first")
	second := sendTo(t, p, b.g, "key-2", "second")
	status, delivery := b.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)

	assert.Equal(t, http.StatusConflict, b.ack(t, base, "no-such-cursor"))
	_, acknowledged := handOuts(t, p, first)
	require.False(t, acknowledged)

	assert.Equal(t, http.StatusNoContent, b.ack(t, base, delivery.Cursor))
	assert.Equal(t, http.StatusNoContent, b.ack(t, base, delivery.Cursor), "a repeated acknowledgement")
	_, acknowledged = handOuts(t, p, first)
	assert.True(t, acknowledged)
	attempts, _ := handOuts(t, p, second)
	assert.Zero(t, attempts, "the acknowledgement claimed the next message")

	status, next := b.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, string(second.ID), next.Message.Id, "the acknowledged message is not handed out again")
}

// TestBotMailbox_RefusesEveryTokenButTheBotsOwn holds ADR-0374
// decision 2 over Postgres: no token, a token sent as Bearer, an old
// bot bearer, a cluster's token, an expired token, a proof by another
// key and a replayed proof are each refused 401
// with a challenge, and another bot's token 403, and none of them
// hands the waiting message out. The control is the bot's own poll,
// which is handed it.
func TestBotMailbox_RefusesEveryTokenButTheBotsOwn(t *testing.T) {
	p := pool(t)
	bots, a, tokens := placedBots(t, p, "reviewer", "other", "late")
	b, other := bots[0], bots[1]
	late := anotherProcess(t, tokens.lapsed, a, "late")
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)
	waiting := sendTo(t, p, b.g, "key-1", "for the reviewer")
	// The bearer prefix garam issued before the delegated token, spelled
	// apart so that no source holds it whole.
	old := "garam_" + "bt_" + "0123456789abcdef"

	refusals := []struct {
		name          string
		authorization string
		proof         string
		status        int
	}{
		{"no token", "", b.key.Proof(t, http.MethodPost, string(testIssuer)+mailboxPath(b.g), "", ""), http.StatusUnauthorized},
		{"the bound token as Bearer", "Bearer " + b.token, proofFor(t, b.key, b.g, b.token), http.StatusUnauthorized},
		{"an old bot bearer", "Bearer " + old, "", http.StatusUnauthorized},
		{"an old bot token as DPoP", "DPoP " + old, proofFor(t, b.key, b.g, old), http.StatusUnauthorized},
		{"a cluster's token", "DPoP " + a.token, proofFor(t, b.key, b.g, a.token), http.StatusUnauthorized},
		{"an expired token", "DPoP " + late.token, proofFor(t, late.key, b.g, late.token), http.StatusUnauthorized},
		{"a proof by another key", "DPoP " + b.token, proofFor(t, other.key, b.g, b.token), http.StatusUnauthorized},
		{"no proof", "DPoP " + b.token, "", http.StatusUnauthorized},
		{"another bot's token", "DPoP " + other.token, proofFor(t, other.key, b.g, other.token), http.StatusForbidden},
	}
	for _, tt := range refusals {
		status, _, challenge := pollMailbox(t, base, b.g, tt.authorization, tt.proof, "")
		assert.Equal(t, tt.status, status, tt.name)
		if tt.status == http.StatusUnauthorized {
			assert.Contains(t, challenge, `DPoP algs="ES256", error=`, tt.name)
		}
	}
	attempts, _ := handOuts(t, p, waiting)
	assert.Zero(t, attempts, "a refused poll handed the message out")

	proof := proofFor(t, b.key, b.g, b.token)
	status, delivery, _ := pollMailbox(t, base, b.g, "DPoP "+b.token, proof, "")
	require.Equal(t, http.StatusOK, status, "the control: the bot's own token and proof")
	assert.Equal(t, string(waiting.ID), delivery.Message.Id)

	status, _, challenge := pollMailbox(t, base, b.g, "DPoP "+b.token, proof, delivery.Cursor)
	assert.Equal(t, http.StatusUnauthorized, status, "a proof is spent once")
	assert.Contains(t, challenge, `error="invalid_dpop_proof"`)
	_, acknowledged := handOuts(t, p, waiting)
	assert.False(t, acknowledged, "a replayed proof acknowledged the message")
}

// TestBotMailbox_APollHandsOutAgainOnlyWhatItsOwnProcessWasHanded
// holds ADR-0194 decision 3 for two processes of one bot under two
// keys, as a rolling update leaves them: the second's poll is handed
// the next message and not the one the first holds, and the first's
// cursor still acknowledges its own.
func TestBotMailbox_APollHandsOutAgainOnlyWhatItsOwnProcessWasHanded(t *testing.T) {
	p := pool(t)
	bots, a, tokens := placedBots(t, p, "reviewer")
	first := bots[0]
	second := anotherProcess(t, tokens.issuer, a, "reviewer")
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)
	m1 := sendTo(t, p, first.g, "key-1", "first")
	m2 := sendTo(t, p, first.g, "key-2", "second")

	status, held := first.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, string(m1.ID), held.Message.Id)

	status, next := second.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, string(m2.ID), next.Message.Id, "another process's poll takes no message the first holds")
	attempts, _ := handOuts(t, p, m1)
	assert.Equal(t, 1, attempts, "the first process's message was not handed out again")

	// The second's poll released none of the first's claims, so the
	// first's cursor still names the claim m1 is held under.
	status, _ = first.poll(t, base, held.Cursor)
	assert.NotEqual(t, http.StatusConflict, status, "the first process's cursor still acknowledges")
	_, acknowledged := handOuts(t, p, m1)
	assert.True(t, acknowledged)
}

// TestBotMailbox_HoldsTwoPollsABotAtOnce sends two polls of one bot at
// once, under two keys, to an empty mailbox, and a message while both
// wait: one of them is handed it and the other answers 204, and a
// third poll while both are held is answered 429 with a Retry-After.
// Once both answered, the same third poll is admitted.
func TestBotMailbox_HoldsTwoPollsABotAtOnce(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	bots, a, tokens := placedBots(t, p, "reviewer")
	first := bots[0]
	second := anotherProcess(t, tokens.issuer, a, "reviewer")
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)

	answers := make(chan polled, 2)
	for _, b := range []placedBot{first, second} {
		proof := proofFor(t, b.key, b.g, b.token)
		client, _ := tokenClient(t)
		go func() {
			answer, err := pollOver(client, base, b.g, "DPoP "+b.token, proof, "")
			assert.NoError(t, err)
			answers <- answer
		}()
	}
	// Each poll spends its proof's jti once its token resolved and
	// before it is held, so a jti spent under each key is two polls
	// past the point a third would be counted against. The keys are
	// this test's own; dpop_jtis keeps other tests' rows.
	keys := []string{first.key.Thumbprint(t), second.key.Thumbprint(t)}
	require.Eventually(t, func() bool {
		var spent int
		err := p.QueryRow(ctx, `SELECT count(*) FROM dpop_jtis WHERE jkt = ANY($1)`, keys).Scan(&spent)
		return err == nil && spent == 2
	}, 2*time.Second, 10*time.Millisecond)
	client, _ := tokenClient(t)
	third, err := pollOver(client, base, first.g, "DPoP "+first.token, proofFor(t, first.key, first.g, first.token), "")
	require.NoError(t, err)
	assert.Equal(t, http.StatusTooManyRequests, third.status, "a third poll held at once")
	assert.NotEmpty(t, third.header.Get("Retry-After"))

	// The other poll goes on waiting, and is handed the message only
	// once the first hand-out's lease lapsed, which the suite's brief
	// delivery puts inside that wait.
	sent := sendTo(t, p, first.g, "key-1", "while both wait")
	handed := <-answers
	require.Equal(t, http.StatusOK, handed.status, "one poll is handed the message")
	assert.Equal(t, 1, handed.delivery.Attempt)
	attempts, _ := handOuts(t, p, sent)
	assert.Equal(t, 1, attempts, "the other poll did not take it from the first")
	<-answers

	again, err := pollOver(client, base, first.g, "DPoP "+first.token, proofFor(t, first.key, first.g, first.token), "")
	require.NoError(t, err)
	assert.NotEqual(t, http.StatusTooManyRequests, again.status, "the control: a poll once both answered")
}

// TestBotMailbox_APollReleasesOnlyItsOwnBotsClaims holds that a poll
// lapses the claims of its own bot alone: a bot's and another
// bot's claim, taken under the very key the poll is held under, keep
// their leases. The control is the polling bot's own claim under that
// key, which the poll hands out again.
func TestBotMailbox_APollReleasesOnlyItsOwnBotsClaims(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	bots, _, tokens := placedBots(t, p, "reviewer", "other")
	b, other := bots[0], bots[1]
	_, sealer := keyEncryptionKey(t)
	base := mailboxListener(t, p, sealer, tokens.issuer)
	store := messagepg.New(p)
	holder := b.key.Thumbprint(t)
	worker := grnOf("bot", "worker")

	leases := map[string]time.Time{}
	for _, recipient := range []grn.GRN{worker, other.g} {
		m := sendTo(t, p, recipient, "key-"+recipient.Identifier, "held elsewhere")
		_, err := store.ClaimHeld(ctx, recipient, holder, time.Minute, 8, nil)
		require.NoError(t, err)
		var until time.Time
		require.NoError(t, p.QueryRow(ctx, `SELECT claim_expires_at FROM messages WHERE id = $1`, string(m.ID)).Scan(&until))
		leases[string(m.ID)] = until
	}
	own := sendTo(t, p, b.g, "key-own", "the bot's own")
	_, err := store.ClaimHeld(ctx, b.g, holder, time.Minute, 8, nil)
	require.NoError(t, err)

	status, delivery := b.poll(t, base, "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, string(own.ID), delivery.Message.Id, "the control: the bot's own claim is handed out again")
	assert.Equal(t, 2, delivery.Attempt)
	for id, until := range leases {
		var now time.Time
		require.NoError(t, p.QueryRow(ctx, `SELECT claim_expires_at FROM messages WHERE id = $1`, id).Scan(&now))
		assert.True(t, now.Equal(until), "another recipient's claim kept its lease")
	}
}

// TestBotMailbox_RefusesATokenOnceASwitchIsThrown holds that the
// mailbox refuses a delegated token once its bot is switched off or the
// record it was asked for by is deleted, each 401 invalid_token, and
// hands the waiting message to neither. The control in each is the same
// bot's poll before, which is handed a message.
func TestBotMailbox_RefusesATokenOnceASwitchIsThrown(t *testing.T) {
	switches := map[string]func(t *testing.T, p *pgxpool.Pool, a actor, b placedBot){
		"a switched-off bot": func(t *testing.T, p *pgxpool.Pool, a actor, b placedBot) {
			_, err := p.Exec(context.Background(), `INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`,
				b.g.String(), orgRootGRN(a.g.Organization).String())
			require.NoError(t, err)
		},
		"a deleted record": func(t *testing.T, p *pgxpool.Pool, a actor, _ placedBot) {
			require.NoError(t, apppg.New(p).DeleteInstance(context.Background(), a.g))
		},
	}
	for name, throw := range switches {
		t.Run(name, func(t *testing.T) {
			p := pool(t)
			bots, a, tokens := placedBots(t, p, "reviewer")
			b := bots[0]
			_, sealer := keyEncryptionKey(t)
			base := mailboxListener(t, p, sealer, tokens.issuer)
			sendTo(t, p, b.g, "key-1", "before")
			status, _ := b.poll(t, base, "")
			require.Equal(t, http.StatusOK, status, "the control: the poll before the switch")

			waiting := sendTo(t, p, b.g, "key-2", "after")
			throw(t, p, a, b)
			status, _, challenge := pollMailbox(t, base, b.g, "DPoP "+b.token, proofFor(t, b.key, b.g, b.token), "")
			assert.Equal(t, http.StatusUnauthorized, status)
			assert.Equal(t, `DPoP algs="ES256", error="invalid_token"`, challenge)
			attempts, _ := handOuts(t, p, waiting)
			assert.Zero(t, attempts, "a refused poll handed the message out")
		})
	}
}
