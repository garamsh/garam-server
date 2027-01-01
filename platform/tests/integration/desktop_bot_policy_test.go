//go:build policyservice

package integration_test

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	platformsdk "github.com/garamsh/garam/lib/platform-sdk-go"
	"github.com/garamsh/garam/lib/session"
)

// The cases here hold the two ends of a desktop's bot to each other:
// garam's lib/session, which the desktop app signs in and calls with,
// against the routes, the issuer and the policy service it calls.
// Neither end is a stand-in, so what one answers and the other does not
// take fails here. The scopes are those the app asks for each call.

const (
	desktopClient = "desktop"
	mailScope     = "iam:message.send"
	readScope     = "iam:document.read"
	writeScope    = "iam:document.write"
	commentScope  = "iam:document.comment"
	workScope     = "iam:product.work"
)

// consoleFront is the console's rewrite of /api/ to the browser API,
// which takes the prefix off: what the desktop reaches at garam's
// address. Any other address is reached as it is.
type consoleFront struct{ api *url.URL }

func (f consoleFront) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "garam.test" {
		to := req.Clone(req.Context())
		to.URL.Scheme, to.URL.Host, to.Host = f.api.Scheme, f.api.Host, f.api.Host
		to.URL.Path = strings.TrimPrefix(req.URL.Path, "/api")
		to.URL.RawPath = strings.TrimPrefix(req.URL.RawPath, "/api")
		req = to
	}
	return http.DefaultTransport.RoundTrip(req)
}

// desktopWorld is accessWorld with ada signed in on a desktop, and what
// a bot is served beside Cowork.
type desktopWorld struct {
	*accessWorld
	desktop *session.Session
	issuer  *identity.Issuer
}

func newDesktopWorld(t *testing.T) *desktopWorld {
	t.Helper()
	w := &desktopWorld{accessWorld: newAccessWorld(t)}
	p := w.pool
	sessions := authnpg.NewSessionStore(p).WithNativeClients([]string{desktopClient})
	var err error
	w.issuer, err = identity.NewIssuer(delegatedIdentifier, delegatedKey(t), sessions, nil,
		identity.WithClients([]identity.Client{
			{ID: desktopClient, Kind: identity.ClientNative, RedirectURIs: []string{desktopCallback}},
		}, authnpg.NewAuthorizationCodeStore(p), sessions, userpg.New(p)),
		identity.WithDPoP(dpop.NewVerifier(dpoppg.New(p), nil)),
		identity.WithBotOwners(registrationpg.New(p, keySpace(t, p)), orgpg.New(p), botrecordpg.New(p)),
		identity.WithErrands(documentpg.New(p, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(memory.New()))),
		identity.WithDevices(apppg.New(p)), identity.WithPlacedBots(botpg.New(p, keySpace(t, p))), identity.WithRuns(botrunpg.New(p)))
	require.NoError(t, err)
	w.srv.WithIdentity(w.issuer).
		WithBotRecords(botrecordpg.New(p), botpg.New(p, keySpace(t, p))).
		WithPresence(presencepg.New(p)).
		WithChat(chatpg.New(p, keySpace(t, p))).
		WithProducts(productpg.New(p, keySpace(t, p))).
		WithMarket(productpg.New(p, keySpace(t, p))).
		WithContacts(contact.NewService(contactpg.New(p, keySpace(t, p))), operator.NewLimiter(operator.LimiterConfig{
			Limit: contact.SearchesAMinute, Window: time.Minute, MaxKeys: 10,
		}))
	w.defaultRole("edit")
	w.desktop = w.signsInOnADesktop("ada")
	return w
}

// signsInOnADesktop is the session of a desktop whose person signed in
// with the browser that holds their session on the site.
func (w *desktopWorld) signsInOnADesktop(who string) *session.Session {
	w.t.Helper()
	at, err := url.Parse(w.server.URL)
	require.NoError(w.t, err)
	client := &http.Client{Transport: consoleFront{api: at}}
	s := session.New(session.App{Name: "garam-desktop", SignIn: "sign in", Client: desktopClient},
		"https://garam.test", "", client)
	s.Store = session.Store{Vault: session.NewMemoryVault()}
	s.Device = "Ada's laptop"
	w.t.Cleanup(s.Close)

	asked, err := s.Authorize(w.t.Context())
	require.NoError(w.t, err)
	browser, err := http.NewRequest(http.MethodGet, asked.URL, nil)
	require.NoError(w.t, err)
	browser.AddCookie(&http.Cookie{Name: "garam_session", Value: w.tokens[who]})
	res, err := client.Do(browser)
	require.NoError(w.t, err)
	require.NoError(w.t, res.Body.Close())
	require.Equal(w.t, http.StatusOK, res.StatusCode, "the browser came back to the desktop")
	require.NoError(w.t, s.Complete(w.t.Context(), asked))
	return s
}

type desktopCall func(ctx context.Context, api *platformsdk.ClientWithResponses) (*http.Response, error)

// answerTo is what call was answered through the client api.
func answerTo(t *testing.T, api *platformsdk.ClientWithResponses, call desktopCall) (int, map[string]any) {
	t.Helper()
	res, err := call(t.Context(), api)
	require.NoError(t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	out := map[string]any{}
	if len(raw) > 0 {
		require.NoError(t, json.Unmarshal(raw, &out), string(raw))
	}
	return res.StatusCode, out
}

// accepts makes call in the name of the bot ada registered, as the app
// does, and answers what garam said, which is that it was done.
func (w *desktopWorld) accepts(t *testing.T, call desktopCall, scope ...string) map[string]any {
	t.Helper()
	api, err := w.desktop.BotAPI(t.Context(), w.bot.GRN.String(), scope)
	require.NoError(t, err, "a token for %v", scope)
	status, out := answerTo(t, api, call)
	require.Equal(t, 2, status/100, "%d for %v: %v", status, scope, out)
	return out
}

// TestDesktopBot_GaramAcceptsEachCallTheAppMakesInARegisteredBotsName
// signs a desktop in and makes the app's calls as its person's bot, each
// with the scope the app asks for it.
func TestDesktopBot_GaramAcceptsEachCallTheAppMakesInARegisteredBotsName(t *testing.T) {
	w := newDesktopWorld(t)
	slug := w.bot.GRN.Identifier
	type sdk = platformsdk.ClientWithResponses

	t.Run("its state and who opened it", func(t *testing.T) {
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ReportRegisteredBotPresence(ctx, "acme", slug, platformsdk.BotPresenceReport{Status: platformsdk.Online})
		}, mailScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.RecordRegisteredBotAccess(ctx, "acme", slug, platformsdk.BotAccessBody{
				Actor: platformsdk.BotAccessBodyActorOwner, Target: platformsdk.BotAccessBodyTargetChat, OpenedAt: time.Now(),
			})
		}, mailScope)
	})

	t.Run("contacts", func(t *testing.T) {
		scope := []string{"iam:org.member-list", "iam:bot.read", "iam:group.read", "iam:group.member-list", "iam:presence.read", mailScope}
		states := platformsdk.PresenceStates{"working"}
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListContacts(ctx, "acme", &platformsdk.ListContactsParams{PresenceStates: &states})
		}, scope...)
		found := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.SearchContacts(ctx, "acme", &platformsdk.SearchContactsParams{Q: &[]string{"bob"}, PresenceStates: &states})
		}, scope...)
		assert.True(t, mentions(found, w.user("bob").String()), "%v", found)
	})

	t.Run("mail", func(t *testing.T) {
		seats := seatHTTP{w.accessWorld}
		address, _ := seats.make("ada", nil)
		colleague := seats.accept("bob", seats.ask("ada", address, "bob"))
		seat, err := grn.Parse(address)
		require.NoError(t, err)
		status, sent := w.as("bob", http.MethodPost, acmeAPI+"/registered-bots/"+slug+"/mail", map[string]any{"body": "Is it out?"})
		require.Equal(t, http.StatusCreated, status, sent)
		id := sent["id"].(string)

		listed := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListRegisteredBotMail(ctx, "acme", slug, &platformsdk.ListRegisteredBotMailParams{})
		}, mailScope)
		assert.True(t, mentions(listed, id), "%v", listed)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListRegisteredBotMail(ctx, "acme", slug, &platformsdk.ListRegisteredBotMailParams{TeamMail: ptr(true)})
		}, mailScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.TakeRegisteredBotMail(ctx, "acme", slug, id)
		}, mailScope)
		body := platformsdk.BotMailBody{Body: "It is out."}
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ReplyRegisteredBotMail(ctx, "acme", slug, id, body)
		}, mailScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.SendRegisteredBotMail(ctx, "acme", colleague.Identifier, body)
		}, mailScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.SendSeatMail(ctx, "acme", seat.Identifier, body)
		}, mailScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.SendTeamMail(ctx, "acme", w.eng.Identifier, platformsdk.TeamMailBody{Body: "It is out."})
		}, mailScope, "iam:group.read")
	})

	t.Run("chat", func(t *testing.T) {
		// A member's bot writes mail and does not chat: garam takes the
		// token and answers the rule.
		api, err := w.desktop.BotAPI(t.Context(), w.bot.GRN.String(), []string{mailScope})
		require.NoError(t, err)
		status, out := answerTo(t, api, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.PostBotChatMessage(ctx, "acme", slug, platformsdk.ChatDraft{To: w.user("bob").String(), Body: "It is out."})
		})
		assert.Equal(t, http.StatusBadRequest, status, out)
		assert.Equal(t, "chat.bot_takes_messages", out["reason"], out)
	})

	t.Run("pages", func(t *testing.T) {
		made := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.CreateCoworkNode(ctx, "acme", platformsdk.CoworkNodeDraft{Name: "Notes", Body: ptr("What is out.")})
		}, writeScope)
		id := made["id"].(string)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ChangeCoworkNode(ctx, "acme", id, platformsdk.CoworkNodeChange{Body: ptr("What is out now."), Version: ptr(versionOf(made))})
		}, writeScope)
		for name, read := range map[string]desktopCall{
			"list": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkNodes(ctx, "acme", nil)
			},
			"node": func(ctx context.Context, api *sdk) (*http.Response, error) { return api.GetCoworkNode(ctx, "acme", id) },
			"page": func(ctx context.Context, api *sdk) (*http.Response, error) { return api.GetCoworkPage(ctx, "acme", id) },
			"blocks": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkPageBlocks(ctx, "acme", id)
			},
			"backlinks": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkBacklinks(ctx, "acme", id)
			},
			"search": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.SearchCowork(ctx, "acme", &platformsdk.SearchCoworkParams{Q: "out now"})
			},
			"notices": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListBotCoworkNotices(ctx, "acme", slug, &platformsdk.ListBotCoworkNoticesParams{})
			},
			"notices read": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ReadBotCoworkNotices(ctx, "acme", slug, platformsdk.CoworkNoticesRead{Ids: &[]string{uuid.NewString()}})
			},
		} {
			t.Run(name, func(t *testing.T) { w.accepts(t, read, readScope) })
		}

		comment := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.CommentCoworkNode(ctx, "acme", id, platformsdk.CoworkCommentDraft{Body: "noted"})
		}, commentScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListCoworkComments(ctx, "acme", id, &platformsdk.ListCoworkCommentsParams{})
		}, readScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ChangeCoworkComment(ctx, "acme", id, comment["id"].(string), platformsdk.CoworkCommentChange{Resolved: ptr(true)})
		}, commentScope, readScope)
	})

	t.Run("memory", func(t *testing.T) {
		made := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.RememberCowork(ctx, "acme", slug, platformsdk.CoworkNodeDraft{Name: "Habits", Body: ptr("Bob reads mornings.")})
		}, writeScope)
		id := made["id"].(string)
		made = w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ChangeCoworkMemory(ctx, "acme", slug, id, platformsdk.CoworkNodeChange{Body: ptr("Bob reads at noon."), Version: ptr(versionOf(made))})
		}, writeScope)
		for name, read := range map[string]desktopCall{
			"list": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkMemory(ctx, "acme", slug, &platformsdk.ListCoworkMemoryParams{})
			},
			"node": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.GetCoworkMemory(ctx, "acme", slug, id)
			},
			"pages": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkMemoryPages(ctx, "acme", slug, &platformsdk.ListCoworkMemoryPagesParams{})
			},
			"page": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.GetCoworkMemoryPage(ctx, "acme", slug, id)
			},
		} {
			t.Run(name, func(t *testing.T) { w.accepts(t, read, readScope) })
		}
		var moved platformsdk.MovedMemory
		raw, err := json.Marshal(map[string]any{"pages": []map[string]any{{"id": id, "version": versionOf(made)}}})
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &moved))
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ForgetMovedMemory(ctx, "acme", slug, moved)
		}, writeScope)
		again := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.RememberCowork(ctx, "acme", slug, platformsdk.CoworkNodeDraft{Name: "Places", Body: ptr("The plans are in Notes.")})
		}, writeScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ForgetCoworkMemory(ctx, "acme", slug, again["id"].(string))
		}, writeScope)
	})

	t.Run("tasks", func(t *testing.T) {
		task := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.CreateCoworkTask(ctx, "acme", platformsdk.CoworkTaskDraft{Title: "Read the notes", Assignee: ptr(w.bot.GRN.String())})
		}, writeScope)
		id := task["page"].(string)
		given := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.CreateCoworkTask(ctx, "acme", platformsdk.CoworkTaskDraft{Title: "Check them", Assignee: ptr(w.user("bob").String())})
		}, writeScope, mailScope)
		for name, read := range map[string]desktopCall{
			"list": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListBotCoworkTasks(ctx, "acme", slug, &platformsdk.ListBotCoworkTasksParams{})
			},
			"task": func(ctx context.Context, api *sdk) (*http.Response, error) { return api.GetCoworkTask(ctx, "acme", id) },
			"questions": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkQuestions(ctx, "acme", id)
			},
			"moves": func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.ListCoworkTaskMoves(ctx, "acme", id, &platformsdk.ListCoworkTaskMovesParams{})
			},
		} {
			t.Run(name, func(t *testing.T) { w.accepts(t, read, readScope) })
		}
		for _, move := range []platformsdk.CoworkTaskMoveDraft{
			{Move: platformsdk.CoworkTaskTake},
			{Move: platformsdk.CoworkTaskProgress, Note: ptr("Half read.")},
		} {
			move.Over = task["last"].(map[string]any)["id"].(string)
			task = w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
				return api.MoveCoworkTask(ctx, "acme", id, move)
			}, writeScope)
		}

		on := given["page"].(string)
		status, out := w.as("bob", http.MethodPost, pages+"/"+on+"/task/moves", map[string]any{
			"move": "ask", "to": w.bot.GRN.String(), "over": given["last"].(map[string]any)["id"],
			"ask": map[string]any{"text": "How far?"},
		})
		require.Equal(t, http.StatusOK, status, out)
		status, asked := w.as("bob", http.MethodGet, pages+"/"+on+"/questions", nil)
		require.Equal(t, http.StatusOK, status, asked)
		question := listed(asked["questions"])[0]["id"].(string)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.AnswerCoworkQuestion(ctx, "acme", on, question, platformsdk.CoworkAnswerDraft{Words: ptr("Half.")})
		}, readScope)
	})

	t.Run("the product board", func(t *testing.T) {
		products := productpg.New(w.pool, keySpace(t, w.pool))
		made, err := products.Create(t.Context(), orgRootGRN("acme"), product.Draft{Name: "Releases", Manager: w.user("ada").String()})
		require.NoError(t, err)
		deliver, err := products.AddProcess(t.Context(), orgRootGRN("acme"), made.ID, product.ProcessDraft{Name: "Deliver", Owner: w.bot.GRN.String()})
		require.NoError(t, err)
		plan, err := products.AddProcess(t.Context(), orgRootGRN("acme"), made.ID,
			product.ProcessDraft{Name: "Plan", Owner: w.bot.GRN.String(), Next: []string{deliver.ID}})
		require.NoError(t, err)

		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) { return api.ListProducts(ctx, "acme") }, "iam:product.read")
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.GetProductBoard(ctx, "acme", made.ID)
		}, "iam:product.read")
		item := w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.AddProductItem(ctx, "acme", platformsdk.ProductItemDraft{Process: plan.ID, Title: "0.2"})
		}, workScope)["id"].(string)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ChangeProductItem(ctx, "acme", item, platformsdk.ProductItemText{Title: "0.2.0"})
		}, workScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.HandOnProductItem(ctx, "acme", item, platformsdk.ProductHandOn{Next: []string{deliver.ID}})
		}, workScope)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.FinishProductItem(ctx, "acme", item)
		}, workScope)
	})

	t.Run("a connection's token", func(t *testing.T) {
		connections := connectionStackOver(t, w.pool, orgRootGRN("acme"), orgRootGRN("globex"))
		connections.connect(t, "tracker", "tracker")
		_, err := connections.service.SetAllowList(t.Context(), orgRootGRN("acme"), "tracker",
			connection.AllowList{Bots: []grn.GRN{w.bot.GRN}}, w.user("ada"))
		require.NoError(t, err)
		_, err = connections.service.SetBotConnection(t.Context(), orgRootGRN("acme"), "tracker", w.bot.GRN,
			connection.ValueAllow, w.user("ada"))
		require.NoError(t, err)
		w.srv.WithConnections(connections.service)
		w.accepts(t, func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.IssueRegisteredBotConnectionToken(ctx, "acme", slug, platformsdk.RegisteredBotConnectionTokenRequest{Connection: "tracker"})
		}, "iam:bot.secret-use")
	})
}

// TestDesktopBot_GaramAcceptsEachCallTheAppMakesInARunOfAnErrand takes
// an errand of ada's on her desktop with its personal bot and makes the
// calls of the run, by a token of the errand alone.
func TestDesktopBot_GaramAcceptsEachCallTheAppMakesInARunOfAnErrand(t *testing.T) {
	w := newDesktopWorld(t)
	type sdk = platformsdk.ClientWithResponses
	page := w.page("Ship", "page")["id"].(string)
	status, task := w.assign("ada", page, w.user("ada").String())
	require.Equal(t, http.StatusOK, status, task)

	ada, err := w.desktop.SignedIn(t.Context())
	require.NoError(t, err)
	status, bot := answerTo(t, ada, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.DeclarePersonalBot(ctx, platformsdk.PersonalBotDeclaration{Name: "Scout", Pc: ptr(errandDesk)})
	})
	require.Equal(t, 2, status/100, bot)
	errand := uuid.New()
	status, out := w.as("ada", http.MethodPut, tasks+"/"+page+"/errand",
		map[string]any{"id": errand, "bot": bot["grn"], "over": task["last"].(map[string]any)["id"]})
	require.Equal(t, http.StatusOK, status, out)
	status, out = answerTo(t, ada, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.ListMyErrands(ctx, &platformsdk.ListMyErrandsParams{Pc: errandDesk})
	})
	require.Equal(t, http.StatusOK, status, out)
	require.True(t, mentions(out, errand.String()), "%v", out)
	key, err := session.NewRunKey()
	require.NoError(t, err)
	thumbprint, err := key.Thumbprint()
	require.NoError(t, err)
	status, out = answerTo(t, ada, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.TakeMyErrand(ctx, errand, platformsdk.ErrandTake{Key: thumbprint, Pc: errandDesk})
	})
	require.Equal(t, http.StatusOK, status, out)

	runs := func(t *testing.T, scope string, call desktopCall) map[string]any {
		t.Helper()
		api, err := w.desktop.ErrandAPI(t.Context(), bot["grn"].(string), errand.String(), key, []string{scope})
		require.NoError(t, err, "a token for %s", scope)
		status, out := answerTo(t, api, call)
		require.Equal(t, 2, status/100, "%d for %s: %v", status, scope, out)
		return out
	}
	runs(t, readScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.KeepMyErrandRun(ctx, errand, platformsdk.ErrandKeep{})
	})
	lines := runs(t, readScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.ListCoworkPageBlocks(ctx, "acme", page)
	})
	for name, read := range map[string]desktopCall{
		"page": func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.GetCoworkPage(ctx, "acme", page)
		},
		"task": func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.GetCoworkTask(ctx, "acme", page)
		},
		"questions": func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListCoworkQuestions(ctx, "acme", page)
		},
		"moves": func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListCoworkTaskMoves(ctx, "acme", page, &platformsdk.ListCoworkTaskMovesParams{})
		},
		"pages under it": func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListCoworkPages(ctx, "acme", &platformsdk.ListCoworkPagesParams{Parent: &page})
		},
		"comments": func(ctx context.Context, api *sdk) (*http.Response, error) {
			return api.ListCoworkComments(ctx, "acme", page, &platformsdk.ListCoworkCommentsParams{})
		},
	} {
		t.Run(name, func(t *testing.T) { runs(t, readScope, read) })
	}
	edited := runs(t, writeScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.EditCoworkPage(ctx, "acme", page, platformsdk.CoworkPageEdit{
			Version: versionOf(lines), Blocks: []platformsdk.CoworkBlockEdit{{Text: ptr("found")}},
		})
	})
	assert.Equal(t, "applied", edited["outcome"], edited)
	runs(t, writeScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.CreateCoworkPage(ctx, "acme", platformsdk.CoworkPageDraft{Title: ptr("Notes"), Body: ptr("found"), Parent: &page})
	})
	now := runs(t, readScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.GetCoworkTask(ctx, "acme", page)
	})
	runs(t, writeScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.MoveCoworkTask(ctx, "acme", page, platformsdk.CoworkTaskMoveDraft{
			Move: platformsdk.CoworkTaskProgress, Note: ptr("Half."), Over: now["last"].(map[string]any)["id"].(string),
		})
	})
	runs(t, writeScope, func(ctx context.Context, api *sdk) (*http.Response, error) {
		return api.HandBackToMyOwner(ctx, errand, platformsdk.ErrandHandBack{Done: "Half.", Left: "The rest.", Why: "It needs you."})
	})
}

// TestDesktopBot_CodehubIsAnsweredTheBotOfATokenTheAppExchanged
// exchanges for a token as the app gives one to a bot's process, and
// asks the machine listener about it as codehub does with the proof it
// verified.
func TestDesktopBot_CodehubIsAnsweredTheBotOfATokenTheAppExchanged(t *testing.T) {
	w := newDesktopWorld(t)
	process := dpoptest.NewKey(t)
	jwk, err := json.Marshal(process.PublicJWK(t))
	require.NoError(t, err)

	token, err := w.desktop.ExchangeForBot(t.Context(), w.bot.GRN.String(), jwk, identity.AudienceCodehub, []string{"codehub:repo.read"})
	require.NoError(t, err)
	assert.Equal(t, "DPoP", token.TokenType, "the app gives a bot's process no other")

	private := serviceKey(t)
	machine := &issuerStack{deviceStack: &deviceStack{pool: w.pool},
		keys: identity.ServiceKeys{codehubSlug: {publicKey(t, private)}}}
	codehub := installationOf("acme", codehubSlug)
	status, body := introspectBound(t, machine.machineListener(t, w.issuer), private, codehub, token.AccessToken, process.Thumbprint(t))
	require.Equal(t, http.StatusOK, status, body)
	var answer struct {
		Active bool
		Sub    string
		Act    struct{ Sub string }
		Scope  string
	}
	require.NoError(t, json.Unmarshal([]byte(body), &answer))
	assert.True(t, answer.Active, body)
	assert.Equal(t, w.user("ada").String(), answer.Sub)
	assert.Equal(t, w.bot.GRN.String(), answer.Act.Sub)
	assert.Equal(t, "codehub:repo.read", answer.Scope)
}

// introspectBound asks the machine listener about token, naming the key
// of the proof that came with it.
func introspectBound(t *testing.T, listener string, private *rsa.PrivateKey, principal grn.GRN, token, jkt string) (int, string) {
	t.Helper()
	return post(t, listener+"/oauth/introspect", url.Values{
		"token": {token}, "client_id": {principal.String()}, "dpop_jkt": {jkt},
		"client_assertion":      {principalAssertion(t, private, principal, "")},
		"client_assertion_type": {operator.ClientAssertionTypeJWT},
	})
}
