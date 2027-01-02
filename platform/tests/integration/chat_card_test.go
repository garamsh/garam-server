package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/card"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	platformsdk "github.com/garamsh/garam/lib/platform-sdk-go"
)

// cardAudience is who the bot's token is for: the platform.
const cardAudience = "https://garam.test/api"

// cardWorld is an organization with a bot on a cluster that works on a
// turn of its owner's, served by the platform with cards.
type cardWorld struct {
	workWorld
	cards     *chatpg.Cards
	decisions *currentDecisions
	server    *httptest.Server
	instance  grn.GRN
	issuer    *identity.Issuer
	sessions  map[grn.GRN]string
	admin     grn.GRN
	logged    *lockedBuffer
}

// newCardWorld serves the card's world, set up further by more.
func newCardWorld(t *testing.T, name string, more ...func(*api.Server, *pgxpool.Pool)) cardWorld {
	t.Helper()
	ctx := context.Background()
	w := cardWorld{
		workWorld: workWorld{registrationWorld: newRegistrationWorld(t, name), t: t, log: &lockedBuffer{}},
		logged:    &lockedBuffer{},
		sessions:  map[grn.GRN]string{},
		admin:     grnOf("user", name+"-admin"),
	}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(w.logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	require.NoError(t, w.users.Create(ctx, user.New(w.admin, "Ann")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, w.admin, org.RoleAdmin)))

	w.docs = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.chats = chatpg.New(w.pool, w.docs)
	w.cards = chatpg.NewCards(w.docs)
	w.docs = w.docs.OnAnswered(chatpg.TaskAnswered)
	w.instance = instancesOf(t, w.pool, installConnector(t, w.registrationWorld), 1)[0]
	w.bot = declareClusterBot(t, w.registrationWorld, w.instance, "decl-"+name)

	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	sessions := authnpg.NewSessionStore(w.pool)
	w.issuer, err = identity.NewIssuer(cardAudience, key, sessions, nil,
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)),
		identity.WithBotOwners(registrationpg.New(w.pool, w.docs), orgsOn(w.pool), botrecordpg.New(w.pool)),
		identity.WithDevices(apppg.New(w.pool)), identity.WithPlacedBots(botpg.New(w.pool, keySpace(t, w.pool))), identity.WithRuns(botrunpg.New(w.pool)))
	require.NoError(t, err)
	for _, who := range []grn.GRN{w.owner, w.sender, w.admin} {
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(ctx, token, authn.NewSession(who, time.Hour)))
		w.sessions[who] = token
	}

	w.decisions = newCurrentDecisions(w.pool)
	srv := api.NewServer(w.users, w.orgs, botpg.NewExecutionStore(w.pool), operatorpg.New(w.pool), nil,
		sessions, nil, nil, nil, nil, w.decisions, cli.NewAuthorityService(w.pool, w.decisions),
		api.Config{SessionTTL: time.Hour, TokenURL: testTokenURL}).
		WithIdentity(w.issuer).
		WithChat(w.chats).
		WithChatCards(w.cards).
		WithCowork(w.docs).
		WithTasks(taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks))).
		WithContacts(contact.NewService(contactpg.New(w.pool, keySpace(t, w.pool))), nil)
	for _, set := range more {
		set(srv, w.pool)
	}
	w.server = httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
	}))
	t.Cleanup(w.server.Close)
	w.turn = w.ask()
	return w
}

// person is the desktop's client, signed in as who.
func (w cardWorld) person(who grn.GRN) *platformsdk.ClientWithResponses {
	w.t.Helper()
	c, err := platformsdk.NewClientWithResponses(w.server.URL, platformsdk.WithRequestEditorFn(
		func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+w.sessions[who])
			return nil
		}))
	require.NoError(w.t, err)
	return c
}

// asCardBot is a client presenting a delegated token of the bot on its
// cluster.
func (w cardWorld) asCardBot() *platformsdk.ClientWithResponses {
	w.t.Helper()
	return w.asCardBotWith(message.ActionSend)
}

// asCardBotWith is asCardBot with a token for scope.
func (w cardWorld) asCardBotWith(scope ...string) *platformsdk.ClientWithResponses {
	w.t.Helper()
	key := dpoptest.NewKey(w.t)
	issued, err := w.issuer.IssueDelegation(context.Background(), identity.Delegation{
		Owner: w.org, Bot: w.bot, Scope: scope, ClientID: w.instance.String(),
		Audience: cardAudience, KeyThumbprint: key.Thumbprint(w.t), Lifetime: signer.MaxDelegationLifetime,
	})
	require.NoError(w.t, err)
	c, err := platformsdk.NewClientWithResponses(w.server.URL, platformsdk.WithRequestEditorFn(
		func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", dpop.TokenType+" "+issued.Token)
			claims := dpoptest.Claims(r.Method, cardAudience+r.URL.EscapedPath(), time.Now())
			claims["ath"] = dpop.TokenHash(issued.Token)
			r.Header.Set(dpop.Header, key.Sign(w.t, key.Header(w.t), claims))
			return nil
		}))
	require.NoError(w.t, err)
	return c
}

// choose is a card of two buttons whose words are all secret.
func chooseDraft() platformsdk.ChatCardDraft {
	note := secret + " note"
	return platformsdk.ChatCardDraft{
		Kind: "choose", Message: secret + " which one?",
		Choices: &[]struct {
			Label       string  `json:"label"`
			Note        *string `json:"note,omitempty"`
			Recommended *bool   `json:"recommended,omitempty"`
		}{{Label: secret + " one", Note: &note}, {Label: "two"}},
	}
}

func contactDraft(ids ...string) platformsdk.ChatCardDraft {
	return platformsdk.ChatCardDraft{Kind: "contact", Message: secret + " who?", Contacts: &ids}
}

// put has the bot ask, and answers the status and the reason refused.
func (w cardWorld) put(d platformsdk.ChatCardDraft) (int, string) {
	w.t.Helper()
	res, err := w.asCardBot().AskInBotChatWithResponse(context.Background(), platformsdk.Org(w.org.Identifier), d)
	require.NoError(w.t, err)
	return res.StatusCode(), cardReason(res.Body)
}

func cardReason(body []byte) string {
	_, rest, ok := strings.Cut(string(body), `"reason":"`)
	if !ok {
		return ""
	}
	reason, _, _ := strings.Cut(rest, `"`)
	return reason
}

// waiting is the one card of the owner's chat, as the app reads it.
func (w cardWorld) waiting() platformsdk.ChatCard {
	w.t.Helper()
	cards := w.cardsOf(w.owner)
	require.NotEmpty(w.t, cards)
	return cards[0]
}

func (w cardWorld) cardsOf(who grn.GRN) []platformsdk.ChatCard {
	w.t.Helper()
	res, err := w.person(who).ListChatCardsWithResponse(context.Background(), platformsdk.Org(w.org.Identifier),
		&platformsdk.ListChatCardsParams{With: w.bot.String()})
	require.NoError(w.t, err)
	if res.StatusCode() == http.StatusNotFound {
		return nil
	}
	require.NotNil(w.t, res.JSON200, string(res.Body))
	return res.JSON200.Cards
}

// press has who answer the card id at revision.
func (w cardWorld) press(who grn.GRN, id, revision, action, pick, words string) *platformsdk.AnswerChatCardResponse {
	w.t.Helper()
	draft := platformsdk.ChatCardAnswerDraft{Action: platformsdk.ChatCardAnswerDraftAction(action), Revision: revision}
	if pick != "" {
		draft.Pick = &pick
	}
	if words != "" {
		draft.Words = &words
	}
	res, err := w.person(who).AnswerChatCardWithResponse(context.Background(), platformsdk.Org(w.org.Identifier), id, draft)
	require.NoError(w.t, err)
	return res
}

func (w cardWorld) turns() int {
	w.t.Helper()
	return countRows(w.t, w.pool, `SELECT count(*) FROM bot_chat_turns`)
}

func TestChatCard_APressIsSaidInTheChatAsATurnForTheBot(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardpress")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)

	c := w.waiting()
	assert.Equal(t, secret+" which one?", c.Message)
	assert.Equal(t, platformsdk.ChatCardState("open"), c.State)
	assert.Equal(t, w.turn.Message, c.Turn)
	require.Len(t, c.Choices, 2)
	mine, err := w.person(w.owner).ListMyChatCardsWithResponse(ctx, &platformsdk.ListMyChatCardsParams{})
	require.NoError(t, err)
	require.NotNil(t, mine.JSON200, string(mine.Body))
	require.Len(t, mine.JSON200.Cards, 1)
	assert.Equal(t, c.Id, mine.JSON200.Cards[0].Id)
	assert.NotEmpty(t, *mine.JSON200.Cards[0].BotName)
	assert.Empty(t, found(t, w.pool, secret+" "), "no table holds a word of it")

	before := w.turns()
	res := w.press(w.owner, c.Id, c.Revision, "accept", "0", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Equal(t, platformsdk.ChatCardState("answered"), res.JSON200.Card.State)
	require.NotNil(t, res.JSON200.Message)
	assert.Equal(t, secret+" one", res.JSON200.Message.Body)
	assert.Equal(t, c.Id, *res.JSON200.Message.Card)
	assert.Equal(t, before+1, w.turns())
	note, err := w.cards.Note(ctx, w.org, res.JSON200.Message.Id)
	require.NoError(t, err)
	assert.Contains(t, note, "place 0", "the bot is told what was pressed")

	again := w.press(w.owner, c.Id, c.Revision, "accept", "1", "")
	assert.Equal(t, http.StatusConflict, again.StatusCode())
	assert.Equal(t, "chat.answered", cardReason(again.Body))
	require.NotNil(t, again.ApplicationproblemJSON409, string(again.Body))
	require.NotNil(t, again.ApplicationproblemJSON409.Detail)
	assert.NotContains(t, *again.ApplicationproblemJSON409.Detail, secret)
	assert.NotContains(t, w.logged.String(), secret, "no log holds a word of it")
}

func TestChatCard_OnlyWhoWasAskedMayAnswer(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardwho")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	c := w.waiting()
	before := w.turns()

	for name, who := range map[string]grn.GRN{"another member": w.sender, "an administrator": w.admin} {
		assert.Equal(t, http.StatusNotFound, w.press(who, c.Id, c.Revision, "accept", "0", "").StatusCode(), name)
		assert.Empty(t, w.cardsOf(who), name)
	}
	outsider := grnOf("user", "cardwho-outsider")
	require.NoError(t, w.users.Create(ctx, user.New(outsider, "Eve")))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(outsider, time.Hour)))
	w.sessions[outsider] = token
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound},
		w.press(outsider, c.Id, c.Revision, "accept", "0", "").StatusCode(), "another organization's person")

	// The bot's own token answers nothing.
	res, err := w.asCardBot().AnswerChatCardWithResponse(ctx, platformsdk.Org(w.org.Identifier), c.Id,
		platformsdk.ChatCardAnswerDraft{Action: "accept", Revision: c.Revision})
	require.NoError(t, err)
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, res.StatusCode(), string(res.Body))
	assert.Equal(t, before, w.turns())
	assert.Equal(t, platformsdk.ChatCardState("open"), w.waiting().State)
}

func TestChatCard_ABotAsksOnlyWithTheOneTurnItWorksOn(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardturn")
	_, err := w.chats.Post(ctx, w.org, w.sender.String(), false, chat.Draft{To: w.bot.String(), Body: "ping"})
	require.NoError(t, err)
	status, reason := w.put(chooseDraft())
	assert.Equal(t, http.StatusNoContent, status, "one that waits to be taken is no turn in hand: %s", reason)
	execSQL(t, w.pool, `DELETE FROM bot_chat_cards`)
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_id = gen_random_uuid() WHERE claim_id IS NULL`)
	status, reason = w.put(chooseDraft())
	assert.Equal(t, http.StatusConflict, status, "two turns at once")
	assert.Equal(t, "chat.no_turn", reason)

	execSQL(t, w.pool, `DELETE FROM bot_chat_turns WHERE message_id <> $1`, w.turn.Message)
	other := chooseDraft()
	elsewhere := uuid.NewString()
	other.Turn = &elsewhere
	status, reason = w.put(other)
	assert.Equal(t, "chat.no_turn", reason, "%d a turn the body names that is not this one", status)

	status, _ = w.put(chooseDraft())
	assert.Equal(t, http.StatusNoContent, status)
	status, reason = w.put(chooseDraft())
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, "chat.asked", reason, "one card a turn")
}

func TestChatCard_ANewQuestionTakesBackTheOneBefore(t *testing.T) {
	w := newCardWorld(t, "cardtake")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	first := w.waiting()
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now()`)
	w.turn = w.ask()
	status, _ = w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)

	res := w.press(w.owner, first.Id, first.Revision, "accept", "0", "")
	assert.Equal(t, http.StatusConflict, res.StatusCode())
	assert.Equal(t, "chat.card_withdrawn", cardReason(res.Body))
	assert.Len(t, w.cardsOf(w.owner), 2)
}

func TestChatCard_TwoPressesAtOnceAnswerOnce(t *testing.T) {
	w := newCardWorld(t, "cardtwice")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	c := w.waiting()
	before := w.turns()

	got := make(chan int, 2)
	for _, pick := range []string{"0", "1"} {
		go func() { got <- w.press(w.owner, c.Id, c.Revision, "accept", pick, "").StatusCode() }()
	}
	assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, []int{<-got, <-got})
	assert.Equal(t, before+1, w.turns())
}

func TestChatCard_LosingTheBotLeavesOnlyClosing(t *testing.T) {
	w := newCardWorld(t, "cardlost")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	c := w.waiting()
	w.decisions.forbid(w.owner, org.ActionBotChat)
	before := w.turns()

	res := w.press(w.owner, c.Id, c.Revision, "accept", "0", "")
	assert.Equal(t, http.StatusForbidden, res.StatusCode(), string(res.Body))
	res = w.press(w.owner, c.Id, c.Revision, "cancel", "", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Nil(t, res.JSON200.Message)
	assert.Equal(t, before, w.turns())
}

func TestChatCard_APickedContactApprovesNothing(t *testing.T) {
	w := newCardWorld(t, "cardcontact")
	status, _ := w.put(contactDraft(w.sender.String(), "grn:elsewhere/iam/user/nobody"))
	assert.Equal(t, http.StatusNotFound, status, "one contact the bot may not name")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_cards`))

	status, _ = w.put(contactDraft(w.sender.String()))
	require.Equal(t, http.StatusNoContent, status)
	c := w.waiting()
	require.NotEmpty(t, c.Facts)
	assert.Equal(t, "Bob", c.Facts[0].Value)
	granted := countRows(t, w.pool, `SELECT count(*) FROM policy_outbox`)
	res := w.press(w.owner, c.Id, c.Revision, "accept", "0", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Equal(t, "Bob", res.JSON200.Message.Body)

	// What a bot may send stays the policy's to say: the pick adds
	// nothing the policy service is given.
	assert.Equal(t, granted, countRows(t, w.pool, `SELECT count(*) FROM policy_outbox`))
}

func TestChatCard_ChangedFactsAreShownAgain(t *testing.T) {
	w := newCardWorld(t, "cardchanged")
	status, _ := w.put(contactDraft(w.sender.String()))
	require.Equal(t, http.StatusNoContent, status)
	c := w.waiting()
	execSQL(t, w.pool, `UPDATE users SET nickname = 'Robert' WHERE grn = $1`, w.sender.String())

	res := w.press(w.owner, c.Id, c.Revision, "accept", "0", "")
	assert.Equal(t, http.StatusConflict, res.StatusCode())
	assert.Equal(t, "chat.card_changed", cardReason(res.Body))
	now := w.waiting()
	assert.NotEqual(t, c.Revision, now.Revision)
	assert.Equal(t, "Robert", now.Facts[0].Value)
	res = w.press(w.owner, now.Id, now.Revision, "accept", "0", "")
	assert.NotNil(t, res.JSON200, string(res.Body))
}

func TestChatCard_GoesWithItsChat(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardgone")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	require.NoError(t, w.chats.Delete(ctx, w.org, w.owner.String(), w.bot.String()))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_cards`))
}

func TestChatCard_AKeyRotationKeepsItReadable(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardrotate")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	keys, err := w.docs.SpaceKeys(ctx)
	require.NoError(t, err)
	var rotated bool
	for _, k := range keys {
		if k.Owner == w.org.String() && k.Latest {
			_, err := w.docs.Rotate(ctx, k)
			require.NoError(t, err)
			rotated = true
		}
	}
	require.True(t, rotated)
	require.NoError(t, w.docs.Seal(ctx))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_cards WHERE key_version = 2`))
	assert.Equal(t, secret+" which one?", w.waiting().Message)
}

// askedOnATask is a world where the bot has asked its owner a card on
// a task it holds.
func askedOnATask(t *testing.T, name string) (cardWorld, platformsdk.ChatCard) {
	t.Helper()
	w := newCardWorld(t, name)
	bot := w.bot.String()
	w.decisions.permit(w.owner, org.ActionDocumentWrite)
	// The cluster's bot asks with its organization as the subject, whose
	// side the policy service decides by tenant isolation alone.
	w.decisions.permit(w.org, org.ActionDocumentWrite)
	made, err := w.person(w.owner).CreateCoworkTaskWithResponse(context.Background(),
		platformsdk.Org(w.org.Identifier), platformsdk.CoworkTaskDraft{Title: "Release", Assignee: &bot})
	require.NoError(t, err)
	require.NotNil(t, made.JSON201, string(made.Body))

	d := chooseDraft()
	d.Task = &struct {
		Id   string `json:"id"`
		Over string `json:"over"`
	}{Id: made.JSON201.Page, Over: made.JSON201.Last.Id}
	status, reason := w.put(d)
	require.Equal(t, http.StatusNoContent, status, reason)
	c := w.waiting()
	require.NotNil(t, c.Task)
	return w, c
}

// answerOnTheTask presses the second button of c's question as the owner.
func (w cardWorld) answerOnTheTask(c platformsdk.ChatCard) {
	w.t.Helper()
	button := 1
	res, err := w.person(w.owner).AnswerCoworkQuestionWithResponse(context.Background(),
		platformsdk.Org(w.org.Identifier), c.Task.Id, c.Task.Question, platformsdk.CoworkAnswerDraft{Button: &button})
	require.NoError(w.t, err)
	require.Equal(w.t, http.StatusOK, res.StatusCode(), string(res.Body))
}

// A card about a task draws the task's question, which is answered on
// the task; the answer is then said in the chat.
func TestChatCard_ATasksCardIsAnsweredOnTheTask(t *testing.T) {
	w, c := askedOnATask(t, "cardtask")

	pressed := w.press(w.owner, c.Id, c.Revision, "accept", "0", "")
	assert.Equal(t, http.StatusBadRequest, pressed.StatusCode(), "the task's own operation answers it")

	before := w.turns()
	w.answerOnTheTask(c)
	assert.Equal(t, before+1, w.turns(), "the bot goes on")
	now := w.waiting()
	assert.Equal(t, platformsdk.ChatCardState("answered"), now.State)
	require.NotNil(t, now.Answer)
	assert.Equal(t, "1", *now.Answer.Pick)
	assert.Empty(t, found(t, w.pool, secret+" "), "no table holds a word of it")
	assert.NotContains(t, w.logged.String(), secret)
}

// Who may no longer chat with the bot still answers the task, and that
// answer begins no turn.
func TestChatCard_LosingTheBotAnswersATaskWithNoTurn(t *testing.T) {
	w, c := askedOnATask(t, "cardtasklost")
	w.decisions.forbid(w.owner, org.ActionBotChat)
	before := w.turns()
	w.answerOnTheTask(c)
	assert.Equal(t, before, w.turns())
}

func TestChatCard_ABotAsksNoMoreThanTenAMinute(t *testing.T) {
	w := newCardWorld(t, "cardrate")
	for range chat.CardsPerMinute {
		status, reason := w.put(chooseDraft())
		require.Equal(t, http.StatusNoContent, status, reason)
		execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now()`)
		w.turn = w.ask()
	}
	status, reason := w.put(chooseDraft())
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "chat.card_rate", reason)
}

// noCardKeys runs the store's transactions where no space key can be had.
type noCardKeys struct{ pool *pgxpool.Pool }

func (k noCardKeys) WithSpaceKeys(ctx context.Context, _ string, fn func(t pgx.Tx, keys seal.Keys) error) error {
	t, err := k.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback(ctx) }()
	if err := fn(t, noKey{}); err != nil {
		return err
	}
	return t.Commit(ctx)
}

type noKey struct{}

func (noKey) SealsWords() bool { return true }

var errNoCardKey = errorx.New(errorx.KindUnavailable, "no space key")

func (noKey) Write(context.Context, seal.Owner) (seal.SpaceKey, error) {
	return seal.SpaceKey{}, errNoCardKey
}

func (noKey) Version(context.Context, seal.Owner, int32) (seal.SpaceKey, error) {
	return seal.SpaceKey{}, errNoCardKey
}

// What a person and a bot say through a card is in no row in plaintext:
// not the question, its buttons or the answer, whether it is pressed or
// written on the task, nor the message the answer adds to the chat.
func TestChatCard_NoWordOfItIsKeptInPlaintext(t *testing.T) {
	const words = secret + " the answer in my own words"
	plain := func(w cardWorld, said string) {
		t.Helper()
		for _, table := range []string{"bot_chat_cards", "org_messages"} {
			// A bytea column reads as hexadecimal, so the words are sought
			// in that form too.
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table+` r
				WHERE strpos(r::text, $1) > 0 OR strpos(r::text, encode(convert_to($1, 'UTF8'), 'hex')) > 0`, said), "%s holds %q", table, said)
		}
	}
	t.Run("pressed in the chat", func(t *testing.T) {
		w := newCardWorld(t, "cardsealed")
		status, _ := w.put(chooseDraft())
		require.Equal(t, http.StatusNoContent, status)
		c := w.waiting()

		answered := w.press(w.owner, c.Id, c.Revision, "accept", "", words)

		require.Equal(t, http.StatusOK, answered.StatusCode(), "%s", answered.Body)
		plain(w, secret)
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_messages m JOIN bot_chat_cards k ON k.answer_message_id = m.id
			WHERE m.key_version > 0 AND m.body = ''`))
	})
	t.Run("answered on the task", func(t *testing.T) {
		w, c := askedOnATask(t, "cardtasksealed")

		w.answerOnTheTask(c)

		plain(w, secret)
		assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM org_messages m JOIN bot_chat_cards k ON k.answer_message_id = m.id
			WHERE m.key_version > 0 AND m.body = ''`))
	})
	t.Run("the database takes no card at key version 0", func(t *testing.T) {
		w := newCardWorld(t, "cardunsealed")
		status, _ := w.put(chooseDraft())
		require.Equal(t, http.StatusNoContent, status)

		_, err := w.pool.Exec(context.Background(), `UPDATE bot_chat_cards SET key_version = 0, sealed = 'plain words'`)

		assert.ErrorContains(t, err, "bot_chat_cards_sealed_check")
	})
}

func TestChatCard_OneThatDoesNotOpenKeepsNoOtherBack(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardunread")
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	broken := w.waiting()
	answered := w.press(w.owner, broken.Id, broken.Revision, "accept", "0", "")
	require.NotNil(t, answered.JSON200, string(answered.Body))
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now()`)
	w.turn = w.ask()
	status, _ = w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	execSQL(t, w.pool, `UPDATE bot_chat_cards SET sealed = substring(sealed FOR 5) || decode(repeat('00', 64), 'hex')
		WHERE id = $1`, broken.Id)

	listed := w.cardsOf(w.owner)

	require.Len(t, listed, 2)
	assert.Equal(t, secret+" which one?", listed[0].Message)
	assert.Equal(t, broken.Id, listed[1].Id)
	assert.Empty(t, listed[1].Message)
	assert.Empty(t, listed[1].Choices)
	note, err := w.cards.Note(ctx, w.org, answered.JSON200.Message.Id)
	require.NoError(t, err, "the bot's poll goes on")
	assert.Empty(t, note)
	assert.Contains(t, w.logged.String(), broken.Id)
	assert.NotContains(t, w.logged.String(), secret)
	refused := w.press(w.owner, broken.Id, broken.Revision, "cancel", "", "")
	assert.NotEqual(t, http.StatusOK, refused.StatusCode(), "nothing is saved over what is sealed")
}

func TestChatCard_WithNoKeyNoCardIsMade(t *testing.T) {
	ctx := context.Background()
	w := newCardWorld(t, "cardnokey")
	keyless := chatpg.NewCards(noCardKeys{w.pool})
	turn, err := keyless.Turn(ctx, w.bot)
	require.NoError(t, err)
	err = keyless.Ask(ctx, turn, chat.Card{
		Card: card.Card{ID: uuid.NewString(), Kind: card.KindChoose, Message: secret, State: card.StateOpen},
		Org:  w.org, Bot: w.bot.String(), Person: turn.Person, Turn: turn.Message,
	})
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_cards`))
}

// A bot of any version reads what was pressed, or that a card waits, in
// its turn's body.
func TestChatCard_ThePollTellsTheBotOfTheCard(t *testing.T) {
	ctx := context.Background()
	s := newWorkServed(t, "cardpoll")
	status, first := s.handOut("")
	require.Equal(t, http.StatusOK, status)
	cards := chatpg.NewCards(s.docs)
	turn, err := cards.Turn(ctx, s.bot)
	require.NoError(t, err)
	require.NoError(t, cards.Ask(ctx, turn, chat.Card{
		Card: card.Card{ID: uuid.NewString(), Kind: card.KindChoose, Message: "Which?", State: card.StateOpen,
			Choices: []card.Choice{{Const: "0", Title: "one"}}},
		Org: s.org, Bot: s.bot.String(), Person: turn.Person, Turn: turn.Message,
	}))
	execSQL(t, s.pool, `UPDATE bot_chat_turns SET completed_at = now()`)
	s.post()
	status, next := s.handOut(first.Cursor)
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, next.Turn.Body, "[garam] "+chat.NoteWaits)
}

// chatCardsMigration adds the cards.
const chatCardsMigration = 234

// Going back drops the cards, and coming up again keeps none.

func TestMigration000234_ChatCardsGoBackAndComeUpAgain(t *testing.T) {
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000234")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(chatCardsMigration))
	require.NoError(t, m.Migrate(230))
	require.NoError(t, m.Migrate(chatCardsMigration))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM bot_chat_cards`))
}

// severalDraft is a card that takes several answers and suggests two,
// asked in a situation.
func severalDraft() platformsdk.ChatCardDraft {
	d := chooseDraft()
	situation, yes := secret+" situation", true
	d.Context, d.Multiple = &situation, &yes
	for i := range *d.Choices {
		(*d.Choices)[i].Recommended = &yes
	}
	return d
}

func (w cardWorld) picks(c platformsdk.ChatCard, picks ...string) *platformsdk.AnswerChatCardResponse {
	w.t.Helper()
	res, err := w.person(w.owner).AnswerChatCardWithResponse(context.Background(), platformsdk.Org(w.org.Identifier),
		c.Id, platformsdk.ChatCardAnswerDraft{Action: "accept", Revision: c.Revision, Picks: &picks})
	require.NoError(w.t, err)
	return res
}

func TestChatCard_ItKeepsItsSituationAndTakesSeveralAnswers(t *testing.T) {
	w := newCardWorld(t, "cardseveral")
	status, reason := w.put(severalDraft())
	require.Equal(t, http.StatusNoContent, status, reason)

	c := w.waiting()
	require.NotNil(t, c.Context)
	assert.Equal(t, secret+" situation", *c.Context)
	require.NotNil(t, c.Multiple)
	assert.True(t, *c.Multiple)
	for _, one := range c.Choices {
		require.NotNil(t, one.Recommended)
		assert.True(t, *one.Recommended)
	}
	assert.Empty(t, found(t, w.pool, secret+" "), "no table holds a word of it")

	res := w.picks(c, "1", "0")
	require.NotNil(t, res.JSON200, string(res.Body))
	require.NotNil(t, res.JSON200.Card.Answer.Picks)
	assert.Equal(t, []string{"0", "1"}, *res.JSON200.Card.Answer.Picks)
	assert.Nil(t, res.JSON200.Card.Answer.Pick)
	assert.Equal(t, secret+" one, two", res.JSON200.Message.Body)
	note, err := w.cards.Note(context.Background(), w.org, res.JSON200.Message.Id)
	require.NoError(t, err)
	assert.Contains(t, note, "places 0, 1", "the bot is told what was pressed")
}

// An app that knows no Multiple presses one button alone.
func TestChatCard_OnePressOfSeveralIsOnePick(t *testing.T) {
	w := newCardWorld(t, "cardoldapp")
	status, reason := w.put(severalDraft())
	require.Equal(t, http.StatusNoContent, status, reason)
	c := w.waiting()
	res := w.press(w.owner, c.Id, c.Revision, "accept", "1", "")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Equal(t, "1", *res.JSON200.Card.Answer.Pick)
	assert.Equal(t, []string{"1"}, *res.JSON200.Card.Answer.Picks)
	assert.Equal(t, "two", res.JSON200.Message.Body)
}

func TestChatCard_APressOfAnotherSituationAnswersNothing(t *testing.T) {
	w := newCardWorld(t, "cardsituation")
	status, reason := w.put(severalDraft())
	require.Equal(t, http.StatusNoContent, status, reason)
	was := w.waiting()
	execSQL(t, w.pool, `DELETE FROM bot_chat_cards`)
	other := severalDraft()
	situation := "Something else happened"
	other.Context = &situation
	status, reason = w.put(other)
	require.Equal(t, http.StatusNoContent, status, reason)

	now := w.waiting()
	now.Revision = was.Revision
	res := w.picks(now, "0")
	assert.Equal(t, http.StatusConflict, res.StatusCode())
	assert.Equal(t, "chat.card_changed", cardReason(res.Body))
}

func TestChatCard_RefusesWhatItsKindDoesNotTake(t *testing.T) {
	w := newCardWorld(t, "cardrefused")
	yes, link := true, "See https://example.com"
	two := severalDraft()
	two.Multiple = nil
	linked := chooseDraft()
	linked.Context = &link
	contacts := contactDraft(w.sender.String())
	contacts.Multiple = &yes
	onATask := severalDraft()
	onATask.Task = &struct {
		Id   string `json:"id"`
		Over string `json:"over"`
	}{Id: uuid.NewString(), Over: uuid.NewString()}
	for name, d := range map[string]platformsdk.ChatCardDraft{
		"two suggestions of one answer": two,
		"a link in the situation":       linked,
		"several contacts":              contacts,
		"several answers on a task":     onATask,
	} {
		status, reason := w.put(d)
		assert.Equal(t, http.StatusBadRequest, status, name)
		assert.Equal(t, "chat.card_draft", reason, name)
	}
}

// One pick sent as a list is said by its label, as a single press is.
func TestChatCard_OnePickSentAsAListIsSaidByItsLabel(t *testing.T) {
	w := newCardWorld(t, "cardonepick")
	status, reason := w.put(severalDraft())
	require.Equal(t, http.StatusNoContent, status, reason)
	res := w.picks(w.waiting(), "1")
	require.NotNil(t, res.JSON200, string(res.Body))
	assert.Equal(t, "two", res.JSON200.Message.Body)
}
