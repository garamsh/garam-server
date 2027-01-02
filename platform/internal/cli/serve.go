package cli

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	apigen "github.com/garamsh/garam-server/platform/api"
	accesslogpg "github.com/garamsh/garam-server/platform/internal/accesslog/postgres"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	automationpg "github.com/garamsh/garam-server/platform/internal/automation/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
	botpluginpg "github.com/garamsh/garam-server/platform/internal/botplugin/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	botwaitpg "github.com/garamsh/garam-server/platform/internal/botwait/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	appconn "github.com/garamsh/garam-server/platform/internal/connection"
	appconnmcp "github.com/garamsh/garam-server/platform/internal/connection/mcp"
	appconnpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	directmessagepg "github.com/garamsh/garam-server/platform/internal/directmessage/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/health"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	keptsecretpg "github.com/garamsh/garam-server/platform/internal/keptsecret/postgres"
	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam-server/platform/internal/photo"
	photopg "github.com/garamsh/garam-server/platform/internal/photo/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/presence"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam-server/platform/internal/product"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackcall "github.com/garamsh/garam-server/platform/internal/slackapp/call"
	slackcallpg "github.com/garamsh/garam-server/platform/internal/slackapp/call/postgres"
	slackpost "github.com/garamsh/garam-server/platform/internal/slackapp/post"
	slackpg "github.com/garamsh/garam-server/platform/internal/slackapp/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam-server/platform/internal/watch"
	watchpg "github.com/garamsh/garam-server/platform/internal/watch/postgres"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	webhookpg "github.com/garamsh/garam-server/platform/internal/webhook/postgres"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
	"github.com/jackc/pgx/v5"
)

// newServeAPICommand constructs `garam serve api`: the OpenAPI HTTP
// backend. Its decisions come from the policy service (ADR-0146).
func newServeAPICommand() *cobra.Command {
	return &cobra.Command{
		Use:   "api",
		Short: "Serve the OpenAPI HTTP backend",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serveAPI(cmd)
		},
	}
}

func serveAPI(cmd *cobra.Command) error {
	ctx, stop := serveSignalContext(cmd.Context())
	defer stop()

	obs, err := newObservability(ctx, serviceAPI)
	if err != nil {
		return err
	}
	defer obs.close(ctx)

	pool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	google, err := googleProvider(ctx, authn.GoogleConfig{
		ClientID:     envOr(envGoogleClientID, ""),
		ClientSecret: envOr(envGoogleClientSecret, ""),
		RedirectURL:  envOr(envGoogleRedirectURL, ""),
	})
	if err != nil {
		return err
	}
	apple, err := appleProvider(ctx, appleSettings{
		clientID:    envOr(envAppleClientID, ""),
		teamID:      envOr(envAppleTeamID, ""),
		keyID:       envOr(envAppleKeyID, ""),
		keyFile:     envOr(envApplePrivateKeyFile, ""),
		redirectURL: envOr(envAppleRedirectURL, ""),
	})
	if err != nil {
		return err
	}

	appSignIn := appSignInSettings{
		googleClientID:     envOr(envGoogleClientID, ""),
		googleAppClientIDs: envOr(envGoogleAppClientIDs, ""),
		appleClientID:      envOr(envAppleClientID, ""),
		appleAppClientID:   envOr(envAppleAppClientID, ""),
	}
	appTokens, err := appSignInTokens(ctx, appSignIn)
	if err != nil {
		return err
	}
	appleNotices, err := appSignIn.appleNotices(ctx)
	if err != nil {
		return err
	}

	// A user's delegated authority is the policy service's decision
	// (ADR-0146), so a process without one does not start.
	decisions, relay, closePolicy, err := dialPolicyClients()
	if err != nil {
		return err
	}
	defer closePolicy()

	// What a page says is sealed under a root key garam does not hold,
	// so a process that names none does not start: there is no way to
	// keep a page in plaintext (ADR-0379).
	keys, err := coworkKeys()
	if err != nil {
		return err
	}

	// Cowork files are kept in a store of their own (ADR-0385). One that
	// is down does not hold the start back, since every other page is
	// served without it.
	files, err := coworkFileSettings()
	if err != nil {
		return err
	}
	if files.Store != nil {
		go reachCoworkFileStore(ctx, obs.logger, files.Store)
	}

	ttl, err := time.ParseDuration(envOr(envSessionTTL, "168h"))
	if err != nil {
		return errorx.Wrap(err, string(envSessionTTL), errorx.KindInvalidArgument)
	}
	sealing, err := envBool(envCoworkSealing, "true")
	if err != nil {
		return err
	}
	cookieSecure, err := envBool(envCookieSecure, "true")
	if err != nil {
		return err
	}
	// The proxies whose X-Forwarded-For names the client of a sign-up
	// (ADR-0353, ADR-0415), in the form the machine listener's list takes.
	trustedProxies, err := machine.ParseTrustedProxies(envOr(envAPITrustedProxies, ""))
	if err != nil {
		return errorx.Wrap(err, string(envAPITrustedProxies))
	}
	edgeProxies, err := machine.ParseTrustedProxies(envOr(envAPIEdgeProxies, ""))
	if err != nil {
		return errorx.Wrap(err, string(envAPIEdgeProxies))
	}
	tokenURL, err := operator.ParseTokenEndpoint(envOr(envMachineTokenURL, ""))
	if err != nil {
		return errorx.Wrap(err, string(envMachineTokenURL))
	}
	connection, err := instanceConnection()
	if err != nil {
		return err
	}
	providers := []authn.Provider{}
	if google != nil {
		providers = append(providers, google)
	}
	if apple != nil {
		providers = append(providers, apple)
	}
	// A watch is a subscription a browser opens here, and the events it
	// reads were forwarded to the machine listener, which is another
	// process (ADR-0017): this one learns of them over the relay and by
	// no other route. A process holding no stream delivers nothing, so
	// receiving runs where the streams are and nowhere else. Losing it
	// leaves the live view dark and every durable path untouched
	// (ADR-0022).
	turnRelay := watchpg.NewRelay(pool)
	watches, err := watch.NewService(watchpg.New(pool), turnRelay, watch.Config{})
	if err != nil {
		return err
	}

	native, err := nativeClientIDs()
	if err != nil {
		return err
	}
	sessions := authnpg.NewSessionStore(pool).WithNativeClients(native)
	clients, err := identityClients(authnpg.NewAuthorizationCodeStore(pool), sessions, userpg.New(pool))
	if err != nil {
		return err
	}
	// Pages' and canvases' Yjs state runs on one engine in the process
	// (ADR-0338).
	yjsEngine, err := yjs.New()
	if err != nil {
		return err
	}
	// What bots' email and the kept answers of their calls take is part of
	// an organization's storage.
	var inbox *agentemailpg.Inbox
	var calls *appconnpg.Calls
	documents := documentpg.New(pool, yjsEngine, keys).WithFiles(documentpg.Files{
		Store: files.Store, FileLimit: files.FileLimit, FilesLimit: files.FilesLimit, Keep: files.Keep,
		Beside: func(ctx context.Context, org grn.GRN) (int64, error) {
			email, err := inbox.Bytes(ctx, org)
			if err != nil {
				return 0, err
			}
			answers, err := calls.Bytes(ctx, org)
			return email + answers, err
		},
	}).OnAnswered(chatpg.TaskAnswered)
	incoming, err := incomingEmailSettings()
	if err != nil {
		return err
	}
	outgoing, err := outgoingEmailSettings()
	if err != nil {
		return err
	}
	inbox = agentemailpg.NewInbox(pool, documents, files.Store, emailRoom{documents}, incoming.storagePercent)
	calls = appconnpg.NewCalls(pool, documents).WithLogger(obs.logger)
	tasks := taskpg.New(documents.Scoped(seal.Tasks))
	starts, err := givenLimits()
	if err != nil {
		return err
	}
	documents.NameTaskErrands(tasks)
	documents.WithNotices(tasks).WithTaskMoves(tasks)
	issuer, err := identityIssuer(sessions, obs.logger,
		append(clients, identity.WithBotOwners(registrationpg.New(pool, nil), orgpg.New(pool), botrecordpg.New(pool)),
			identity.WithDPoP(dpop.NewVerifier(dpoppg.New(pool), nil)),
			identity.WithDevices(apppg.New(pool)), identity.WithPlacedBots(botpg.New(pool, documents)),
			identity.WithErrands(documents), identity.WithTaskErrands(tasks), identity.WithRuns(botrunpg.New(pool)))...)
	if err != nil {
		return err
	}
	// One store keeps the app system's records and an instance's
	// credentials, another what is declared on an instance and what it
	// reports.
	apps := apppg.New(pool)
	bots := botpg.New(pool, documents)
	// A change of a bot's availability, written by the machine process,
	// wakes the polls this one holds (ADR-0197).
	availabilityWakes := bot.NewWakes()
	go documents.ClearFiles(ctx, coworkFilesClearedEvery)
	unsealed, err := newUnsealedRows(obs.registry)
	if err != nil {
		return err
	}
	go documents.RunSealing(ctx, sealingEvery, sealing, unsealed.set)
	// An update kept by any process reaches the streams open here
	// (ADR-0338).
	cursorSealer, err := processSealer("garam cowork cursor")
	if err != nil {
		return err
	}
	liveFeed := documentpg.NewFeed(pool, keys).WithCursorSealer(cursorSealer)
	presences := presencepg.New(pool)
	// A change of presence kept by any process reaches the streams open
	// here over the feed's one connection (ADR-0395 decision 4).
	presenceFeed := presencepg.NewFeed(pool)
	// What the other processes announce is heard over one connection of
	// its own, outside the pool (ADR-0395 decision 4). Losing it leaves
	// the live views and the streams without the others' news and every
	// durable path untouched (ADR-0022, ADR-0338).
	// What a bot suggests its person says next is held here alone, told
	// by the process that took the bot's answer (ADR-0423).
	suggested := &chat.Suggestions{}
	suggestions, err := suggestionCarrier(pool)
	if err != nil {
		return err
	}
	deviceFeed := devicepg.NewFeed()
	askFeed := devicepg.NewAskFeed()
	taker := orgservice.NewTaker(orgservice.Cowork, documents, tasks)
	if err := reportWaiting(taker, obs.registry); err != nil {
		return err
	}
	go func() {
		err := pglisten.Listen(ctx, pool,
			suggestions.Listening(suggested.Hold),
			turnRelay.Listening(watches.Deliver),
			botpg.AvailabilityListening(availabilityWakes),
			liveFeed.Listening(),
			presenceFeed.Listening(),
			deviceFeed.Listening(),
			askFeed.Listening(),
			eventsListening(taker))
		if err != nil && !errors.Is(err, context.Canceled) {
			obs.logger.Error("listener stopped", slog.String("error", err.Error()))
		}
	}()
	presenceBoard := presence.NewBoard(presences, presenceFeed, presence.Gather)
	plugins, err := pluginService(pool)
	if err != nil {
		return err
	}
	connectionKey, err := connectionSealer()
	if err != nil {
		return err
	}
	connections, slackChannels, err := connectionService(ctx, pool, connectionKey, obs.logger)
	if err != nil {
		return err
	}
	notices := map[string]http.Handler{}
	// What was written in Slack goes on time also where the app is no more.
	slackWords := slackpg.NewWords(pool, documents)
	go slackapp.SweepWords(ctx, slackWords, slackapp.WordsSweptEvery, func(err error) {
		obs.logger.Error("deleting what was written in Slack failed", slog.String("error", err.Error()))
	})
	slackNotices, slackLinks, err := slackApp(pool, connections, slackWords, obs.registry, obs.logger)
	if err != nil {
		return err
	}
	if slackNotices != nil {
		notices[api.SlackEventsRoute] = slackNotices
	}
	if slackChannels != nil {
		notices[api.SlackPictureRoute] = api.SlackPicture(slackChannels)
		go slackChannels.Sweep(ctx, slackapp.AnswerKept, func(err error) {
			obs.logger.Warn("forgetting what Slack answered failed", slog.String("error", err.Error()))
		})
	}
	asks := appconn.NewAsks(connections, calls,
		appconn.PolicyRules{Policy: decisions})
	connectionCalls := appconn.NewCalls(asks, botrunpg.New(pool))
	slackCalls := slackcallpg.New(pool, documents, switchHolds(pool))
	if slackChannels != nil {
		writeInSlack(ctx, slackCalls, slackChannels, connectionCalls, obs.logger)
	}
	publicSkills, err := skillCatalog()
	if err != nil {
		return err
	}
	console, err := consoleURL()
	if err != nil {
		return err
	}
	var outbound *agentemail.Outbound
	var email emailEvents
	if outgoing.outbox != nil {
		sends := agentemailpg.NewSends(pool, documents, outgoing.limits, outgoing.stopAt, time.Now).
			WithFiles(files.Store, emailRoom{documents})
		outbound = &agentemail.Outbound{
			Sends: sends, Standing: sends, Outbox: outgoing.outbox, Logger: obs.logger,
			// A deployment that receives no email clears what sends left too.
			Clear: agentemailpg.NewInbox(pool, documents, files.Store, emailRoom{documents}, incoming.storagePercent).ClearObjects,
		}
		if outbound.Returned, err = countReturns(obs.registry); err != nil {
			return err
		}
		if err = countSends(obs.registry, sends); err != nil {
			return err
		}
		email = emailEvents{topics: outgoing.eventTopics, take: outbound.TakeEvent}
	}
	invitationMail, mailEvents, err := mailSetup(pool, console, email)
	if err != nil {
		return err
	}
	notices[sns.Route] = mailEvents
	proxies := api.Proxies{Own: trustedProxies, Edge: edgeProxies}
	emailCodes, err := emailSignUp(pool, invitationMail, proxies, obs.registry)
	if err != nil {
		return err
	}
	domains, err := emailDomains(pool)
	if err != nil {
		return err
	}
	var connecting *agentemail.Service
	if domains != nil {
		connecting = domains.Service
	}
	hooks := webhookpg.New(pool, documents, obs.logger)
	unopened := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "garam_webhook_secrets_unopened_total",
		Help: "Requests to webhooks refused because the webhook's secret did not open.",
	})
	if err := obs.registry.Register(unopened); err != nil {
		return errorx.Wrap(err, "register the webhooks counter", errorx.KindInternal)
	}
	photoUploads, err := envBool(envPhotoUploads, "false")
	if err != nil {
		return err
	}
	accountDeletion, err := envBool(envAccountDeletion, "false")
	if err != nil {
		return err
	}
	exportsServed, err := envBool(envOrgExports, "false")
	if err != nil {
		return err
	}
	staff, err := staffReaders()
	if err != nil {
		return err
	}
	defaultEngine, err := bot.ParseEngine(envOr(envDefaultBotEngine, ""))
	if err != nil {
		return errorx.Wrap(err, string(envDefaultBotEngine))
	}
	own, err := ownHosts()
	if err != nil {
		return err
	}
	deployments, err := app.ParseDeployments([]byte(envOr(envAppDeployments, "")))
	if err != nil {
		return errorx.Wrap(err, string(envAppDeployments))
	}
	fence := orgfence.New(newOrgFences(pool), policyfeed.Bound).WithPages(documents)
	if err := fence.RegisterMetrics(obs.registry); err != nil {
		return err
	}
	erasures := newErasures(pool, obs.logger)
	seats := seatpg.New(pool, documents).WithPageRules(func(org grn.GRN) func(context.Context, []string) error {
		return policyrelay.PageRules(relay, org)
	})
	if connections != nil {
		seats.WithSameService(connections.SameServiceAs)
	}
	srv := api.NewServer(
		userpg.New(pool),
		orgpg.New(pool).WithKeys(documents).WithServices(erasures),
		botpg.NewExecutionStore(pool),
		operatorpg.New(pool),
		watches,
		sessions,
		authnpg.NewOAuthStateStore(pool),
		authnpg.NewPasswordCredentialStore(pool),
		authnpg.NewPasswordAttemptStore(pool),
		providers,
		decisions,
		NewAuthorityService(pool, decisions),
		api.Config{
			SessionTTL:    ttl,
			CookieSecure:  cookieSecure,
			TokenURL:      tokenURL,
			OwnHosts:      own,
			Deployments:   deployments,
			DefaultEngine: defaultEngine,
			// The app store below, which WithApps takes too.
			Installations: apps,
			Connection:    connection,
			Proxies:       proxies,
			// One connection stays for everything that is not a list.
			OrgReadsAtOnce: max(1, int(pool.Config().MaxConns)-1),
		},
	).WithCredentialAudit(auditpg.NewCredentialStore(pool)).
		WithCredentialRecorder(auditpg.NewCredentialStore(pool)).
		WithEventAudit(auditpg.NewEventStore(pool)).
		WithDeviceGrant(authnpg.NewDeviceStore(pool)).
		WithIdentity(issuer).
		WithBotRuns(botrunpg.New(pool)).
		// A registered bot starts on what was given to it when its
		// computer asks, by the rules a cluster's bot is held to.
		WithDeskWork(givenwork.NewDesk(botrunpg.New(pool), tasks, starts)).
		WithBotSwitches(botswitchpg.New(pool)).
		WithAutomations(automationpg.New(documents.Scoped(seal.Words))).
		WithWaits(botwaitpg.New(documents.Scoped(seal.Words))).
		WithPolicyRelay(countedRelay(relay, pool)).
		WithMemberships(policyfeedpg.NewStore(pool)).
		WithFence(fence).
		WithApps(apps, apps, bots, bots, bots).
		WithBotAvailability(bot.NewAvailabilityService(bots, apps, bot.AvailabilityConfig{Wakes: availabilityWakes})).
		WithBotUsage(bots).
		WithTrustPolicies(bots).
		WithRegistrations(registrationpg.New(pool, documents)).
		WithSeats(seats).
		WithBotRecords(botrecordpg.New(pool), bots).
		WithWebhooks(api.Webhooks{Store: hooks, Rates: webhook.NewRates(time.Now), Console: console, Unopened: unopened.Inc}).
		WithProducts(productpg.New(pool, documents)).
		WithChat(chatpg.New(pool, documents)).
		WithChatCards(chatpg.NewCards(documents)).
		WithSuggestions(suggested, suggestions).
		WithChatWorks(chatpg.NewWorks(documents.Scoped(seal.Conversations), obs.logger), presence.Gather*2, presence.Beat, presence.Recheck).
		WithOrgEvents(orgeventpg.New(pool, documents)).
		WithPresence(presences).
		WithContacts(contact.NewService(contactpg.New(pool, documents)), operator.NewLimiter(operator.LimiterConfig{
			Limit: contact.SearchesAMinute, Window: time.Minute, MaxKeys: contactSearchersKept,
		})).
		WithMailbox(messagepg.New(pool, documents)).
		WithTeamMail(teammail.NewService(teammailpg.New(pool, documents))).
		WithDirectMessages(directmessagepg.New(pool, documents)).
		WithPresenceStream(presenceBoard, presence.Beat, presence.Recheck).
		WithCowork(documents).
		WithService(orgservice.Cowork, documents).
		WithTasks(tasks).
		WithDraftKeys(documents).
		WithSkills(documents).
		WithServices(orgservicepg.New(pool)).
		WithErasing(erasures).
		WithLive(documents, liveFeed).
		WithMarket(productpg.New(pool, documents)).
		WithPlugins(plugins).
		WithConnections(connections).
		WithSlackLinks(slackLinks).WithSlackChannels(slackChannels).WithSlackCalls(slackCalls).
		WithConnectionAsks(asks).
		WithConnectionCalls(connectionCalls).
		// No domain connects where no mail service is set.
		WithAgentEmail(agentemail.NewRecipients(agentemailpg.NewMailboxes(pool, documents)), connecting).
		WithEmailReading(agentemailpg.NewSends(pool, documents, agentemail.SendLimits{}, agentemail.StopThresholds{}, time.Now)).
		WithAccounts(accountpg.New(pool, documents).WithServices(erasures)).
		WithAccountDeletion(accountDeletion).
		WithSignIns(authnpg.NewSignInStore(pool)).
		WithHeldSignIns(authnpg.NewHeldSignInStore(pool)).
		WithKnownBrowsers(authnpg.NewKnownBrowserStore(pool)).
		WithSignUps(authnpg.NewSignUpAttemptStore(pool))
	if outbound != nil {
		srv.WithEmailSends(outbound)
		go outbound.Sweep(ctx, sendsSweptEvery, func(err error) {
			obs.logger.Warn("what was due of bots' sends was not all done", slog.String("error", err.Error()))
		})
	}
	if domains != nil {
		metrics, err := newEmailDomainMetrics(obs.registry)
		if err != nil {
			return err
		}
		go lookAtEmailDomains(ctx, domains, metrics, obs.logger)
	}
	// Email is deleted for its age whether or not this deployment still
	// sends or receives any.
	expiry := &agentemail.Expiry{
		Repo: agentemailpg.NewExpiry(pool), Now: time.Now,
		Clear: inbox.ClearObjects,
	}
	go expiry.Sweep(ctx, emailExpiredEvery, func(err error) {
		obs.logger.Warn("what email was due to be deleted was not all deleted", slog.String("error", err.Error()))
	})
	// What was held is released or deleted whether or not this
	// deployment still receives.
	onHold := &agentemail.Held{Repo: inbox, Clear: inbox.ClearObjects}
	go onHold.Sweep(ctx, emailHeldEvery, func(err error) {
		obs.logger.Warn("what held email was due was not all done", slog.String("error", err.Error()))
	})
	if appleNotices != nil {
		srv.WithAppleNotices(appleNotices)
	}
	if connectionKey != nil {
		srv.WithSignInGrants(authnpg.NewSignInGrantStore(pool, connectionKey))
	}
	for _, t := range appTokens {
		srv.WithAppTokens(t)
	}
	if publicSkills != nil {
		srv.WithPublicSkills(publicSkills)
		go publicSkills.Run(ctx, func(err error) {
			obs.logger.Warn("the list of public skills was not read", slog.String("error", err.Error()))
		})
	}
	if invitationMail != nil {
		srv.WithMail(*invitationMail)
	}
	if emailCodes != nil {
		srv.WithEmailSignUp(*emailCodes)
	}

	if err := receiveEmail(ctx, incoming, inbox, obs); err != nil {
		return err
	}
	// It asks the server whether a mention's reader may read the page, so
	// it runs once the server is made.
	taker.Admit = srv.AdmitEvent
	go taker.Run(ctx)

	// A meeting's start wakes the registered bots it names (ADR-0295).
	go srv.WakeMeetings(ctx, meetingWakeEvery)
	// A connection's call handed over too long is unclear, and an ask
	// lapses (ADR-0477 decisions 7 and 11).
	go asks.Sweep(ctx, appconn.CallSweep, func(err error) {
		obs.logger.Warn("connection calls were not swept", slog.String("error", err.Error()))
	})
	// A page's updates are kept for thirty days (ADR-0380).
	go documents.ForgetHistory(ctx, historyForgottenEvery)
	// The output of a bot's steps is kept for seven days (ADR-0418).
	go chat.SweepOutputs(ctx, chatpg.New(pool, documents), chat.OutputSweep, func(err error) {
		obs.logger.Warn("old step output was not removed", slog.String("error", err.Error()))
	})
	// What a webhook's request said is kept for seven days (garam
	// ADR-0428).
	go webhook.Sweep(ctx, hooks, webhooksForgottenEvery, func(err error) {
		obs.logger.Warn("old webhook requests were not forgotten", slog.String("error", err.Error()))
	})
	// What was kept for a person to take is gone once it expires
	// (ADR-0473).
	kept := keptsecretpg.New(pool, documents)
	srv.WithKeptSecrets(kept)
	go keptsecret.Sweep(ctx, kept, keptSecretsForgottenEvery, func(err error) {
		obs.logger.Warn("expired secrets were not forgotten", slog.String("error", err.Error()))
	})
	// The objects of replaced, removed and erased photos are deleted
	// (ADR-0457).
	photos := photo.NewService(photopg.New(pool, documents), files.Store)
	exports, exportsGivenBack, err := orgExports(ctx, obs.registry, pool, documents, relay, files)
	if err != nil {
		return err
	}
	defer exportsGivenBack()
	if exportsServed {
		srv.WithOrgExports(exports)
	}
	staffReads, err := serveStaff(ctx, srv, staff, pool, documents, yjsEngine, keys, files)
	if err != nil {
		return err
	}
	defer staffReads()
	srv.WithPhotos(photos).WithPhotoUploads(photoUploads && files.Store != nil)
	go photo.SweepEvery(ctx, photos, photo.Cleared, func(err error) {
		obs.logger.Warn("old photos were not removed", slog.String("error", err.Error()))
	})
	// What ended of a person's remote devices is deleted (ADR-0447). Their
	// routes are served only where the switch is set.
	devices := device.NewService(devicepg.New(pool), time.Now)
	go devices.SweepEvery(ctx, device.Swept, func(err error) {
		obs.logger.Warn("what ended of the remote devices was not removed", slog.String("error", err.Error()))
	})
	remoteOn, remoteAccounts, err := remoteAccess(envOr(envRemoteDevices, "false"))
	if err != nil {
		return err
	}
	if remoteOn {
		pushers := remotePushers(func(err error) {
			obs.logger.Error("a push service is off: its configuration does not hold", slog.String("error", err.Error()))
		})
		waker := device.NewWaker(devices, pushers, func(err error) {
			obs.logger.Warn("a phone was not woken", slog.String("error", err.Error()))
		})
		// The waker ends after the requests that ask it, so that what they
		// asked last is sent too.
		waking, endWaking := context.WithCancel(context.WithoutCancel(ctx))
		woke := make(chan struct{})
		go func() {
			defer close(woke)
			waker.Run(waking)
		}()
		defer func() {
			endWaking()
			<-woke
		}()
		srv.WithRemoteDevices(devices, api.RemoteStreams{
			Changes: deviceFeed, Beat: api.RemoteBeat, Stopping: ctx.Done(),
			Asks: askFeed, AskWait: api.RemoteAskWait, AskBeat: api.RemoteBeat,
		}).
			WithRemoteWakes(waker)
		if remoteAccounts != nil {
			srv.WithRemoteAccounts(remoteAccounts)
		}
	}
	// Where codes, sign-ups and sign-ins came from (garam ADR-0421).
	go authnpg.ForgetLapsed(ctx, pool, attemptsForgottenEvery)

	gate, stopDelivery, err := startPolicyDelivery(ctx, pool, obs.logger, obs.registry)
	if err != nil {
		return err
	}
	defer stopDelivery()
	srv.WithFeed(gate)
	srv.WithChanges(orgchange.Recorder(pool), orgchange.Numbers(pool))
	srv.WithAccessLog(api.AccessLog{Store: accesslogpg.New(pool), Records: relay, Key: accessLogKey(documents.Scoped(seal.AccessPages))})
	if err := countStartsRefusedFull(obs.registry, srv); err != nil {
		return err
	}
	// A role a bot was given with its seat, that the request that gave it
	// did not tell the policy service of (ADR-0393).
	go srv.TellSeatRoles(orgchange.ByGaram(ctx), seatRolesToldEvery)
	// The open tasks of a seat a bot came to, or that was deleted.
	go srv.MoveSeatTasks(orgchange.ByGaram(ctx), seatTasksMovedEvery)
	if err := orgchange.RegisterMetrics(obs.registry, pool); err != nil {
		return err
	}
	// The deletions of organizations a request did not see through.
	if err := finishOrgErasing(orgchange.ByGaram(ctx), srv, obs.logger, obs.registry); err != nil {
		return err
	}
	if err := eraseAccounts(orgchange.ByGaram(ctx), pool, documents, photos, obs.logger, obs.registry); err != nil {
		return err
	}

	live, err := newLivePreview(pool)
	if err != nil {
		return err
	}
	stopOps, err := obs.listenOps(envOr(envMetricsAddr, defaultMetricsAddr), obs.apiOpsHandler(health.Database(pool)))
	if err != nil {
		return err
	}
	// Closed after the drain below, so the probes answer through it.
	defer stopOps()
	addr := envOr(envHTTPAddr, ":8080")
	httpSrv := apiServer(addr, live.wire(srv, obs.apiHandler(srv, notices), obs))
	obs.logger.Info("serving api", slog.String("addr", addr))
	return obs.serveThenDrain(ctx, httpSrv, httpSrv.ListenAndServe, asks.Drain, appconn.DrainWithin)
}

// pluginService answers the workspace plugins an organization's bot can
// be given. Each organization's registries are read with the
// credentials it set, sealed under the key
// GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE names, a key of their own
// and never the one the message signing keys are sealed under (ADR
// 0335); unset, every registry is read anonymously and a credential is
// refused.
func pluginService(pool *pgxpool.Pool) (*botplugin.Service, error) {
	store := botpluginpg.New(pool)
	cfg := botplugin.Config{DefaultPrefix: envOr(envPluginRegistryPrefix, ""), Credentials: store}
	if path := envOr(envPluginRegistryKeyFile, ""); path != "" {
		sealer, err := ca.NewSealerFromKeyFile(path)
		if err != nil {
			return nil, errorx.Wrap(err, string(envPluginRegistryKeyFile))
		}
		cfg.Sealer = sealer
	}
	registries := func(credential botplugin.CredentialFunc) botplugin.Registry {
		return pluginregistry.New(pluginregistry.Options{Credential: credential})
	}
	return botplugin.NewService(store, registries, cfg), nil
}

// connectionService keeps the organizations' app connections (ADR
// 0342), from the providers GARAM_CONNECTION_PROVIDERS_FILE names, with
// every token sealed under the key GARAM_CONNECTION_KEY_FILE names, a
// key of their own and neither the message signing keys' nor the
// registry credentials'. Without the providers file there is no
// service and the routes answer unavailable; without the key a
// connection is listed and none is made or used. The channels are those of
// garam's own Slack app, nil where no provider is it.
func connectionService(ctx context.Context, pool *pgxpool.Pool, sealer ca.Sealer,
	logger *slog.Logger) (*appconn.Service, *slackapp.Channels, error) {
	path := envOr(envConnectionProvidersFile, "")
	if path == "" {
		return nil, nil, nil
	}
	providers, err := appconn.LoadProviders(path)
	if err != nil {
		return nil, nil, errorx.Wrap(err, string(envConnectionProvidersFile))
	}
	calls, err := connectionCallLimit()
	if err != nil {
		return nil, nil, err
	}
	cfg := appconn.Config{Providers: providers, Logger: logger, Switches: botrecordpg.New(pool),
		Caller: appconnmcp.New(), CallsPerMinute: calls}
	if sealer != nil {
		cfg.Sealer = sealer
	}
	var service *appconn.Service
	var channels *slackapp.Channels
	if slices.ContainsFunc(providers.List, func(p appconn.Provider) bool { return p.SlackApp != nil }) {
		store := slackpg.New(pool, appconnpg.EndByItself)
		channels = slackapp.NewChannels(slackapp.ChannelsConfig{
			Store:   store,
			Methods: slackapp.SlackChannelMethods,
			Token: func(ctx context.Context, w slackapp.Workspace) (string, error) {
				return slackToken(ctx, service, w)
			},
			Ended:  slackapp.EndBy(store),
			Logger: logger,
		})
		cfg.Slack = slackpost.New(slackpost.Config{Channels: channels, Switches: cfg.Switches, Method: slackpost.MethodPost,
			Picture: providers.SlackPictureURL, Logger: logger})
	}
	service = appconn.NewService(appconnpg.New(pool), cfg)
	if err := service.CheckForms(ctx); err != nil {
		return nil, nil, errorx.Wrap(err, string(envConnectionProvidersFile))
	}
	return service, channels, nil
}

// writeInSlack writes what the calls from Slack are answered in their
// threads until ctx is done: the bots' last words and garam's own lines.
func writeInSlack(ctx context.Context, store *slackcallpg.Work, channels *slackapp.Channels, calls *appconn.Calls, logger *slog.Logger) {
	warn := func(what string) func(error) {
		return func(err error) { logger.Warn(what, slog.String("error", err.Error())) }
	}
	go slackcall.NewAnswers(store, calls, slackpost.ToolPost, logger).
		Run(ctx, slackcall.AnswersEvery, warn("posting a bot's answer to a Slack call failed"))
	go slackcall.NewLines(store, channels, slackcall.SlackLineMethods, logger).
		Run(ctx, slackcall.LinesEvery, warn("writing garam's lines in Slack failed"))
}

// slackToken is the app's own token in w.
func slackToken(ctx context.Context, connections *appconn.Service, w slackapp.Workspace) (string, error) {
	token, err := connections.AccessToken(ctx, w.Org, w.Connection)
	return token.AccessToken, err
}

// slackApp is garam's own Slack app (ADR-0478), which one provider of the
// providers file may be: what answers its events, and what links members to
// their accounts there. Both are nil where no provider is it.
func slackApp(pool *pgxpool.Pool, connections *appconn.Service, words slackapp.WordStore, registry prometheus.Registerer,
	logger *slog.Logger) (http.Handler, *slackapp.Links, error) {
	if connections == nil {
		return nil, nil, nil
	}
	p, linkURL, ok := connections.SlackApp()
	if !ok {
		return nil, nil, nil
	}
	taken := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "garam_slack_events_total",
		Help: "Events Slack signed for garam's app, by their type and what each came to. What calls nobody, and is in no thread of a call, is counted here and kept nowhere.",
	}, []string{"type", "came_to"})
	if err := registry.Register(taken); err != nil {
		return nil, nil, errorx.Wrap(err, "register the Slack events counter", errorx.KindInternal)
	}
	store := slackpg.New(pool, appconnpg.EndByItself)
	events := slackapp.NewService(slackapp.Config{
		App:   slackapp.App{ID: p.SlackApp.ID, SigningSecrets: p.SlackApp.SigningSecrets},
		Store: store,
		Words: words,
		Count: func(eventType, cameTo string) { taken.WithLabelValues(eventType, cameTo).Inc() },
	})
	links := slackapp.NewLinks(slackapp.LinksConfig{
		Store: store,
		SignIn: slackapp.SignIn{ClientID: p.ClientID, ClientSecret: p.ClientSecret, Redirect: linkURL,
			Endpoints: slackapp.SlackEndpoints},
		Token: func(ctx context.Context, w slackapp.Workspace) (string, error) {
			return slackToken(ctx, connections, w)
		},
		Ended:  events.Ended,
		Logger: logger,
	})
	return api.SlackEvents(events), links, nil
}

// connectionSealer seals what garam keeps to reach other services as a
// person, under the key GARAM_CONNECTION_KEY_FILE names; nil without one.
func connectionSealer() (ca.Sealer, error) {
	key := envOr(envConnectionKeyFile, "")
	if key == "" {
		return nil, nil
	}
	sealer, err := ca.NewSealerFromKeyFile(key)
	if err != nil {
		return nil, errorx.Wrap(err, string(envConnectionKeyFile))
	}
	return sealer, nil
}

// skillCatalog is garam's list of public skills at the address
// GARAM_SKILL_CATALOG_URL names, nil where it names none. The address
// is an https URL: what is read there is what bots are told.
func skillCatalog() (*skill.Catalog, error) {
	address := envOr(envSkillCatalogURL, "")
	if address == "" {
		return nil, nil
	}
	if u, err := url.Parse(address); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envSkillCatalogURL)+" is an https URL")
	}
	return skill.NewCatalog(address, time.Now), nil
}

// meetingWakeEvery is how often `serve api` takes the meetings' wakes
// whose time came, so a bot is woken at most this long after its
// meeting starts (ADR-0295).
const meetingWakeEvery = 30 * time.Second

// seatRolesToldEvery is how often `serve api` looks for a role of a bot
// in a seat the policy service is still to be told of (ADR-0393).
const seatRolesToldEvery = time.Minute

// seatTasksMovedEvery is how often `serve api` looks for the tasks of a
// seat that are to go to its new bot or back (ADR-0393).
const seatTasksMovedEvery = 10 * time.Second

// historyForgottenEvery is how often `serve api` deletes what is past
// the time a page's updates are kept (ADR-0380).
const historyForgottenEvery = time.Hour

// emailExpiredEvery is how often email that is due for its age is deleted.
const emailExpiredEvery = time.Minute

// emailHeldEvery is how often held email whose domain went on or ended is
// released or deleted.
const emailHeldEvery = time.Minute

// sendsSweptEvery is how often what is due of bots' sends is done.
const sendsSweptEvery = time.Minute

// webhooksForgottenEvery is how often `serve api` forgets what is past
// the time a webhook's request is kept.
const webhooksForgottenEvery = time.Hour

// keptSecretsForgottenEvery is how often expired secrets are deleted.
// One that has expired is answered to nobody in the meantime.
const keptSecretsForgottenEvery = 10 * time.Minute

// attemptsForgottenEvery is how often `serve api` deletes the codes and
// the attempts that bound nothing any more.
const attemptsForgottenEvery = 10 * time.Minute

// contactSearchersKept is how many callers' searches of a minute one
// process counts at once.
const contactSearchersKept = 100_000

// apiServer is the listener `serve api` answers on. It closes each
// connection after one response rather than keeping it alive. The
// console's `/api` rewrite reaches it through a pool whose idle
// sockets never time out and which ignores a Keep-Alive hint, so a
// request reusing a socket as the read deadline closes it was reset
// and answered 500 (#1428). The race is removed rather than narrowed:
// a longer IdleTimeout only moves it.
func apiServer(addr string, handler http.Handler) *http.Server {
	srv := &http.Server{
		Addr:        addr,
		Handler:     handler,
		ReadTimeout: requestReadTimeout,
	}
	srv.SetKeepAlivesEnabled(false)
	return srv
}

// countStartsRefusedFull reports on /metrics the sign-in starts srv
// refused because a table of clients was full.
func countStartsRefusedFull(registry prometheus.Registerer, srv *api.Server) error {
	err := registry.Register(prometheus.NewCounterFunc(prometheus.CounterOpts{
		Name: "garam_sign_in_starts_table_full_total",
		Help: "Sign-in starts refused because the table of clients counted was full.",
	}, func() float64 { return float64(srv.StartsRefusedFull()) }))
	if err != nil {
		return errorx.Wrap(err, "register the sign-in starts counter", errorx.KindInternal)
	}
	return nil
}

// apiHandler is everything `serve api` answers on the port requests
// come to: the spec operations, and what another service tells garam, by
// its route, such as the mail service's events (ADR-0359). A nil handler's
// route is not there.
//
// The generated router matches before the middleware runs, so the log
// line can name the route rather than the path. The last middleware
// listed is the outermost, so recovery runs inside the logging and a
// panic becomes the 500 the line reports. recoverPanics is outermost of
// all, so every route the mux carries is answered rather than dropped,
// and the body bound sits under it for the same reason: one wrapping
// covers every route rather than each decoder in turn. So does the
// refusal of another site's writes (ADR-0435).
func (o *observability) apiHandler(srv apigen.ServerInterface, notices map[string]http.Handler) http.Handler {
	mux := http.NewServeMux()
	for route, notice := range notices {
		if notice != nil {
			mux.Handle(route, notice)
		}
	}
	if s, ok := srv.(*api.Server); ok {
		s.MountStaff(mux, staffMiddlewares(o.logRequests)...)
	}
	handler := apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		BaseRouter:  routerOf(srv, mux),
		Middlewares: append([]apigen.MiddlewareFunc{managingOf(srv), closedOf(srv)}, APIMiddlewares(o.logRequests)...),
		// A parameter the router cannot bind is refused before any
		// handler runs, so this is the only place the surface's own
		// error body reaches that refusal.
		ErrorHandlerFunc: bindingErrorOf(srv),
	})
	if s, ok := srv.(*api.Server); ok {
		s.UndoThrough(handler)
	}
	return o.recoverPanics(boundedAPIBodies(otelhttp.NewHandler(keepOffSpans(api.RefuseOtherSites(handler)), serviceAPI)))
}

// APIMiddlewares is what every operation of the browser API runs under,
// logged by logged.
func APIMiddlewares(logged apigen.MiddlewareFunc) []apigen.MiddlewareFunc {
	return []apigen.MiddlewareFunc{api.WithOutsideWords, api.Deprecations, api.RecordChanges, api.RecoverPanics, logged}
}

// staffMiddlewares is what the routes garam's staff read by run under.
// They change nothing, and no outside words are marked of a person.
func staffMiddlewares(logged func(http.Handler) http.Handler) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{api.RecoverPanics, logged}
}

// routerOf is the router srv's routes are kept in: api.Server leaves
// out those it does not serve.
func routerOf(srv apigen.ServerInterface, mux *http.ServeMux) apigen.ServeMux {
	if s, ok := srv.(*api.Server); ok {
		return s.Router(mux)
	}
	return mux
}

// managingOf holds the operations that manage an organization to what
// was asked about them (ADR-0473).
func managingOf(srv apigen.ServerInterface) apigen.MiddlewareFunc {
	if s, ok := srv.(*api.Server); ok {
		return s.Managing
	}
	return func(next http.Handler) http.Handler { return next }
}

func closedOf(srv apigen.ServerInterface) apigen.MiddlewareFunc {
	if s, ok := srv.(*api.Server); ok {
		return s.Closed
	}
	return func(next http.Handler) http.Handler { return next }
}

// bindingErrorOf is how srv answers a parameter it cannot bind.
func bindingErrorOf(srv apigen.ServerInterface) func(http.ResponseWriter, *http.Request, error) {
	if s, ok := srv.(*api.Server); ok {
		return s.RouteBindingError
	}
	return api.BindingError
}

// apiOpsHandler is what `serve api` answers on its second port, which
// requests are not sent to: the two probes and /metrics (ADR-0426).
func (o *observability) apiOpsHandler(deps ...health.Dependency) http.Handler {
	mux := http.NewServeMux()
	health.Register(mux, deps...)
	mux.Handle("GET /metrics", o.metricsHandler())
	return o.recoverPanics(mux)
}

// boundedAPIBodies bounds each request's body before a decoder
// allocates for it: a file, of the Cowork or of an order, at what its
// routes take, which they answer 413 past, and every other at
// maxRequestBody. The mux is asked for its match and never serves,
// since serving would set the request's Pattern ahead of the router and
// the traces would name it.
func boundedAPIBodies(next http.Handler) http.Handler {
	limits := map[string]int64{
		"PUT /v1/orgs/{org}/cowork/pages/{page}/file": document.MaxFileBytes,
		// A byte past a photo, which the route refuses in its own words.
		"PUT /v1/me/photo": photo.MaxUploadBytes + 1,
		"PUT /v1/orgs/{org}/cowork/nodes/{node}/file":      document.MaxFileBytes,
		"POST /v1/store/files":                             product.MaxFileBytes,
		"POST /v1/orgs/{org}/product-orders/{order}/files": product.MaxFileBytes,
		// A byte past a part, which the route refuses in its own words.
		"PUT /v1/orgs/{org}/cowork/uploads/{upload}/parts/{part}": cowork.PieceSize + 1,
		"POST /v1/webhooks/{webhook}":                             webhook.MaxBody + 1,
		"POST /v1/orgs/{org}/bots/{bot}/email/sends":              api.EmailSendBody,
	}
	files := http.NewServeMux()
	for pattern := range limits {
		files.Handle(pattern, next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxRequestBody)
		if _, pattern := files.Handler(r); pattern != "" {
			limit = limits[pattern]
		}
		http.MaxBytesHandler(next, limit).ServeHTTP(w, r)
	})
}

// envBool reads a boolean environment variable, taking the fallback
// when it is unset. A value it cannot read is refused rather than
// defaulted: an unreadable value would otherwise land on false, and for
// GARAM_COOKIE_SECURE that is the weaker setting.
func envBool(key envName, fallback string) (bool, error) {
	b, err := strconv.ParseBool(envOr(key, fallback))
	if err != nil {
		return false, errorx.Wrap(err, string(key), errorx.KindInvalidArgument)
	}
	return b, nil
}

// remoteAccess reads GARAM_REMOTE_DEVICES: true, false, or the GRNs,
// with commas between them, of the accounts alone the routes are served
// to, which accounts then holds. What is none of them is refused, and
// the refusal does not say what was set.
func remoteAccess(value string) (on bool, accounts []grn.GRN, err error) {
	// Those two words alone: whatever else reads as a boolean could be
	// an element of a list that was meant to name accounts.
	if value == "true" || value == "false" {
		return value == "true", nil, nil
	}
	accounts, ok := accountsOf(value)
	if !ok {
		return false, nil, errorx.New(errorx.KindInvalidArgument, string(envRemoteDevices)+" is true, false or the GRNs of accounts")
	}
	return true, accounts, nil
}

// accountsOf reads the GRNs of accounts with commas between them, and
// answers false where one of them is none.
func accountsOf(value string) ([]grn.GRN, bool) {
	var accounts []grn.GRN
	for _, part := range strings.Split(value, ",") {
		account, err := grn.Parse(strings.TrimSpace(part))
		if err != nil || account.Organization != grn.RootOwner || account.ServiceType != user.ServiceType ||
			account.Ancestors != "" || account.Locator != "" {
			return nil, false
		}
		accounts = append(accounts, account)
	}
	return accounts, true
}

// appleSettings is Sign in with Apple's configuration as the
// environment gives it: the key as a path, read only once all four
// values are present.
type appleSettings struct {
	clientID, teamID, keyID, keyFile, redirectURL string
}

// appleProvider resolves the Apple sign-in provider: nil unless it is
// configured. The five values are set together or not at all, as
// Google's are: a provider without its redirect URL would register and
// then fail at Apple on the first sign-in. The key is read under the key file rule (ADR-0015)
// and parsed at construction, so a key that cannot sign stops startup
// rather than the first sign-in; no error names its bytes.
func appleProvider(ctx context.Context, cfg appleSettings) (authn.Provider, error) {
	set := 0
	for _, v := range []string{cfg.clientID, cfg.teamID, cfg.keyID, cfg.keyFile, cfg.redirectURL} {
		if v != "" {
			set++
		}
	}
	if set == 0 {
		return nil, nil
	}
	if set != 5 {
		return nil, errorx.New(errorx.KindInvalidArgument, "APPLE_CLIENT_ID, APPLE_TEAM_ID, APPLE_KEY_ID, APPLE_PRIVATE_KEY_FILE and APPLE_REDIRECT_URL are set together or not at all")
	}
	key, err := keyfile.Read(cfg.keyFile)
	if err != nil {
		return nil, errorx.Wrap(err, string(envApplePrivateKeyFile))
	}
	p, err := authn.NewAppleProvider(ctx, authn.AppleConfig{
		ClientID:    cfg.clientID,
		TeamID:      cfg.teamID,
		KeyID:       cfg.keyID,
		PrivateKey:  key,
		RedirectURL: cfg.redirectURL,
	})
	if err != nil {
		return nil, errorx.Wrap(err, "apple provider")
	}
	return p, nil
}

// appSignInSettings is what the environment names of the ID tokens
// garam's own app signs in with.
type appSignInSettings struct {
	googleClientID, googleAppClientIDs string
	appleClientID, appleAppClientID    string
}

// audiences answers, by provider, the client ids whose ID tokens the app
// may sign in with. A provider the web does not sign in with has none,
// since the app offers what listProviders names; an app's client id set
// for one is refused.
func (s appSignInSettings) audiences() (map[string][]string, error) {
	var extra []string
	for _, id := range strings.Split(s.googleAppClientIDs, ",") {
		if id = strings.TrimSpace(id); id != "" {
			extra = append(extra, id)
		}
	}
	if s.googleClientID == "" && len(extra) > 0 {
		return nil, errorx.New(errorx.KindInvalidArgument, "GOOGLE_APP_CLIENT_IDS is set only where GOOGLE_CLIENT_ID is")
	}
	if s.appleClientID == "" && s.appleAppClientID != "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "APPLE_APP_CLIENT_ID is set only where APPLE_CLIENT_ID is")
	}
	audiences := map[string][]string{}
	if s.googleClientID != "" {
		audiences["google"] = append([]string{s.googleClientID}, extra...)
	}
	if s.appleAppClientID != "" {
		audiences["apple"] = []string{s.appleAppClientID}
	}
	return audiences, nil
}

// appleNotices reads what Apple tells of the accounts signed in to with it;
// nil where garam does not sign in with Apple.
func (s appSignInSettings) appleNotices(ctx context.Context) (*authn.AppleNotices, error) {
	audiences := s.appleNoticeAudiences()
	if audiences == nil {
		return nil, nil
	}
	notices, err := authn.NewAppleNotices(ctx, audiences, "")
	return notices, errorx.Wrap(err, "apple's notices")
}

// appleNoticeAudiences are what garam signs in with at Apple, on the web
// and in the app.
func (s appSignInSettings) appleNoticeAudiences() []string {
	if s.appleClientID == "" {
		return nil
	}
	audiences := []string{s.appleClientID}
	if s.appleAppClientID != "" {
		audiences = append(audiences, s.appleAppClientID)
	}
	return audiences
}

// appSignInTokens verifies the providers' ID tokens for the app.
func appSignInTokens(ctx context.Context, s appSignInSettings) ([]*authn.AppTokens, error) {
	audiences, err := s.audiences()
	if err != nil {
		return nil, err
	}
	tokens := []*authn.AppTokens{}
	for provider, ids := range audiences {
		t, err := authn.NewAppTokens(ctx, provider, ids, "")
		if err != nil {
			return nil, errorx.Wrap(err, "app sign-in with "+provider)
		}
		tokens = append(tokens, t)
	}
	return tokens, nil
}

// googleProvider resolves the Google sign-in provider: nil unless the
// credentials are configured. OIDC discovery runs at construction, so
// a registered provider has already reached its issuer — a process
// without outbound connectivity pays that round trip only when sign-in
// through Google was asked for, and a discovery failure stops startup
// rather than the first sign-in. One credential without the other is a
// misconfiguration, not half a provider.
func googleProvider(ctx context.Context, cfg authn.GoogleConfig) (authn.Provider, error) {
	if cfg.ClientID == "" && cfg.ClientSecret == "" {
		return nil, nil
	}
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET are set together or not at all")
	}
	p, err := authn.NewGoogleProvider(ctx, cfg)
	if err != nil {
		return nil, errorx.Wrap(err, "google provider")
	}
	return p, nil
}

// accessLogKey answers the key an organization's access log seals its
// page tokens by.
func accessLogKey(keys *sealpg.ScopedKeys) func(context.Context, grn.GRN) (*seal.Page, error) {
	return func(ctx context.Context, org grn.GRN) (*seal.Page, error) {
		var page *seal.Page
		err := keys.WithPages(ctx, "seal access log page", func(_ pgx.Tx, pages seal.PageKeys) (err error) {
			page, err = pages.Write(ctx, seal.Owner{GRN: org.String()}, org.String())
			return err
		})
		return page, err
	}
}
