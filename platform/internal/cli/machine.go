package cli

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	connectiongen "github.com/garamsh/garam-server/platform/api/cluster-connection/v1alpha1"
	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/asking"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/automation"
	automationpg "github.com/garamsh/garam-server/platform/internal/automation/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	appconn "github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/health"
	"github.com/garamsh/garam-server/platform/internal/identity"
	identitypg "github.com/garamsh/garam-server/platform/internal/identity/postgres"
	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam-server/platform/internal/livechannel"
	"github.com/garamsh/garam-server/platform/internal/machine"
	machinepg "github.com/garamsh/garam-server/platform/internal/machine/postgres"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam-server/platform/internal/message/transit"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/watch"
	watchpg "github.com/garamsh/garam-server/platform/internal/watch/postgres"
	connectionspec "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// newServeMachineCommand constructs `garam serve machine`: the
// listener a bot, an operator or an instance authenticates on with
// a token (ADR-0100, ADR-0118). It terminates TLS itself and takes
// neither the browser API's proxy nor its cookie, and it runs as a
// process of its own so the browser-facing one never holds the key
// the message signing keys are sealed under (ADR-0017). The policy
// service decides what it accepts (ADR-0146).
func newServeMachineCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "machine",
		Short: "Serve the listener machine identities authenticate on",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serveMachine(cmd)
		},
	}
}

func serveMachine(cmd *cobra.Command) error {
	ctx, stop := serveSignalContext(cmd.Context())
	defer stop()

	obs, err := newObservability(ctx, serviceMachine)
	if err != nil {
		return err
	}
	defer obs.close(ctx)

	pool, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	keys, err := machineKeyMaterial(
		envOr(envMachineTLSCertFile, ""),
		envOr(envMachineTLSKeyFile, ""),
		envOr(envCAKeyFile, ""),
		envOr(envMachineServerRootFile, ""),
	)
	if err != nil {
		return err
	}

	registrationLimit, err := instanceRegistrationLimit()
	if err != nil {
		return err
	}
	starts, err := givenLimits()
	if err != nil {
		return err
	}
	tokenLifetime, err := botAccessTokenLifetime()
	if err != nil {
		return err
	}

	issuer, err := message.ParseIssuer(envOr(envMachineIssuer, ""))
	if err != nil {
		return errorx.Wrap(err, string(envMachineIssuer))
	}
	signingCustodian, err := transitCustodian()
	if err != nil {
		return err
	}
	// What people and bots write is sealed under a root key garam does
	// not hold, so a process that names none does not start.
	keyring, err := coworkKeys()
	if err != nil {
		return err
	}
	spaceKeys := sealpg.NewKeySpace(pool, keyring)
	tokenURL, err := operator.ParseTokenEndpoint(envOr(envMachineTokenURL, ""))
	if err != nil {
		return errorx.Wrap(err, string(envMachineTokenURL))
	}

	// A malformed value stops the start rather than the first exchange
	// that reads it.
	deployments, err := app.ParseDeployments([]byte(envOr(envAppDeployments, "")),
		identity.AudiencePolicy, string(issuer))
	if err != nil {
		return errorx.Wrap(err, string(envAppDeployments))
	}

	trustedProxies, err := machine.ParseTrustedProxies(envOr(envMachineTrustedProxies, ""))
	if err != nil {
		return errorx.Wrap(err, string(envMachineTrustedProxies))
	}

	idIssuer, err := identityIssuer(authnpg.NewSessionStore(pool), obs.logger,
		identity.WithBotOwners(registrationpg.New(pool, nil), orgpg.New(pool), botrecordpg.New(pool)),
		identity.WithDPoP(dpop.NewVerifier(dpoppg.New(pool), nil)), identity.WithDevices(apppg.New(pool)),
		identity.WithPlacedBots(botpg.New(pool, spaceKeys)), identity.WithRuns(botrunpg.New(pool)))
	if err != nil {
		return err
	}
	idKeys, err := identityServiceKeys(obs.logger)
	if err != nil {
		return err
	}

	// Whom a bot may send to inside its organization is decided by
	// the policy service, and a process with none to ask serves no send
	// (ADR-0321).
	decisions, closeDecisions, err := dialPolicyDecisions()
	if err != nil {
		return err
	}
	defer closeDecisions()

	// A declaration written through `serve api` wakes the polls this
	// process holds on its record (ADR-0187).
	wakes := bot.NewWakes()

	// A bot's availability is judged on each report and on a sweep of
	// this process, and a change of it wakes the polls held on the bot
	// by whichever process wrote it (ADR-0197).
	availabilityWakes := bot.NewWakes()
	availability := bot.NewAvailabilityService(botpg.New(pool, spaceKeys), apppg.New(pool),
		bot.AvailabilityConfig{Wakes: availabilityWakes})
	// A chat turn stopped, watched or deleted by any process wakes the
	// request this one holds on it (ADR-0418).
	turnWakes := chat.NewTurnWakes()
	// A message or a chat turn written by any process wakes the polls its
	// bot holds here (ADR-0491).
	messageWakes, turnArrivals := bot.NewWakes(), bot.NewWakes()
	// All are heard over one connection outside the pool.
	go func() {
		err := pglisten.Listen(ctx, pool,
			botpg.DeclarationsListening(wakes),
			botpg.AvailabilityListening(availabilityWakes),
			chatpg.TurnsListening(turnWakes),
			messagepg.Listening(messageWakes),
			chatpg.ArrivalsListening(turnArrivals))
		if err != nil && !errors.Is(err, context.Canceled) {
			obs.logger.Error("listener stopped", slog.String("error", err.Error()))
		}
	}()
	go availability.Sweep(ctx, bot.AvailabilityRecheck, func(err error) {
		obs.logger.Warn("availability sweep failed", slog.String("error", err.Error()))
	})

	// A bot whose declaration went polls its chat no more, so its open
	// turns are ended with a notice by a sweep instead (ADR-0364).
	go chat.SweepOrphanedTurns(ctx, chatpg.New(pool, spaceKeys), chat.OrphanSweep, func(err error) {
		obs.logger.Warn("orphaned chat turn sweep failed", slog.String("error", err.Error()))
	})

	// The runs of a computer that went quiet are ended, and the old ones
	// deleted (ADR-0475 decisions 1 and 2).
	go botrun.RunSweep(ctx, botrunpg.New(pool), botrun.Sweep, func(err error) {
		obs.logger.Warn("bot run sweep failed", slog.String("error", err.Error()))
	})

	// A run is stopped once somebody who asked in it may no longer give
	// its bot work (ADR-0475 decision 11).
	go botrun.RunRecheck(ctx, botrunpg.New(pool), givenwork.MayStill(decisions), botrun.Sweep, func(err error) {
		obs.logger.Warn("asking again who asked for bot runs failed", slog.String("error", err.Error()))
	})

	// A connector asks this listener for an app connection's token, so
	// it reads the connections as `serve api` does (garam ADR-0344).
	connectionKey, err := connectionSealer()
	if err != nil {
		return err
	}
	connections, _, err := connectionService(ctx, pool, connectionKey, obs.logger)
	if err != nil {
		return err
	}

	live, err := newLiveChannel(pool, obs.logger)
	if err != nil {
		return err
	}
	var hub *livechannel.Hub
	if live != nil {
		hub = live.hub
		go live.serve(ctx, obs.logger)
	}

	suggestions, err := suggestionCarrier(pool)
	if err != nil {
		return err
	}
	srv, err := NewMachineServer(pool, MachineConfig{
		LiveChannel:      hub,
		Availability:     availability,
		Sealer:           keys.sealer,
		SigningCustodian: signingCustodian,
		Issuer:           issuer,
		Certificate:      keys.listener,
		ServerRoot:       keys.serverRoot,
		// The delivery parameters default narrow (ADR-0018), and the
		// defaults are what this process runs on until something asks
		// for another value.
		Delivery:                  message.Config{Wakes: messageWakes},
		BotAccessTokenLifetime:    tokenLifetime,
		InstanceRegistrationLimit: registrationLimit,
		GivenLimits:               starts,
		DeclarationWakes:          wakes,
		TurnWakes:                 turnWakes,
		TurnArrivals:              turnArrivals,
		TokenURL:                  tokenURL,
		Identity:                  idIssuer,
		Deployments:               deployments,
		ServiceKeys:               idKeys,
		Decisions:                 decisions,
		Feed:                      policyfeed.NewObservingGate(policyfeedpg.NewStore(pool), policyfeed.Bound),
		Suggestions:               suggestions,
		Connections:               connections,
		SpaceKeys:                 spaceKeys,
		Logger:                    obs.logger,
		Metrics:                   obs.registry,
	})
	if err != nil {
		return err
	}
	srv.Addr = envOr(envMachineAddr, ":8443")

	stopOps, err := obs.listenOps(envOr(envMetricsAddr, defaultMetricsAddr), obs.machineMetricsHandler())
	if err != nil {
		return err
	}
	defer stopOps()

	// The automations that are due begin in the chats of those who made
	// them, once however many processes look (ADR-0475 decision 13).
	if decisions != nil {
		go automation.RunDue(ctx, automations(pool, spaceKeys), mayChat(decisions), automation.LookEvery, func(err error) {
			obs.logger.Warn("automations that are due were not started", slog.String("error", err.Error()))
		})
	}

	// A probe holds no certificate and reaches no route on the TLS
	// listener, and losing this one must not take that one down.
	healthAddr := envOr(envMachineHealthAddr, ":8444")
	go func() {
		// The tokens and the bots this surface answers for are rows.
		if err := http.ListenAndServe(healthAddr,
			obs.machineProbeHandler(health.Database(pool))); err != nil {
			obs.logger.Error("health listener stopped", slog.String("error", err.Error()))
		}
	}()

	obs.logger.Info("serving machine", slog.String("addr", srv.Addr), slog.String("health_addr", healthAddr))
	if err := obs.serveHTTP(ctx, shutdownGrace, srv, func() error {
		// The address a client connected from is read beneath TLS, off
		// the PROXY header a trusted proxy opens each connection with
		// (ADR-0200); this process still terminates TLS (ADR-0040).
		ln, err := net.Listen("tcp", srv.Addr)
		if err != nil {
			return err
		}
		return srv.ServeTLS(machine.TrustProxies(ln, trustedProxies), "", "")
	}); err != nil {
		return errorx.Wrap(err, "machine serve", errorx.KindInternal)
	}
	return nil
}

// MachineConfig is what `garam serve machine` builds its server from
// beside the database. The command reads each part from the process's
// configuration; a test supplies its own.
type MachineConfig struct {
	// Sealer opens the sealed private keys messages are signed with
	// (ADR-0101) where those are sealed into their rows.
	Sealer ca.Sealer
	// SigningCustodian holds every message signing key created from now
	// on, and the keys sealed under Sealer still sign while current
	// (ADR-0104). Nil seals new keys under Sealer too, as before.
	SigningCustodian message.Custodian
	// Issuer is the value every message signature names as its issuer:
	// this listener's external https origin (ADR-0101).
	Issuer message.Issuer
	// Certificate is what the listener presents (ADR-0040).
	Certificate machine.ServerCertificate
	// ServerRoot is the garam root answered beside every bot access token
	// issued here, for its holder to pin garam by (ADR-0040).
	ServerRoot []byte
	// Delivery governs the message queue (ADR-0018).
	Delivery message.Config
	// SpaceKeys are the organizations' keys, which seal and open what
	// people and bots write to bots. It is required.
	SpaceKeys *sealpg.KeySpace
	// Decisions is the policy service, which decides every message
	// the listener accepts inside an organization (ADR-0321), and, read
	// current, the operations a hosted operator reads back and the
	// authority a user delegates (ADR-0146). Nil answers each as
	// unavailable.
	Decisions policydecision.Service
	// Logger takes one line per served request and every recovered
	// panic.
	Logger *slog.Logger
	// BotAccessTokenLifetime is how long a bot access token is accepted
	// (ADR-0100); zero is the default, and bot.NewRecordService bounds it.
	BotAccessTokenLifetime time.Duration
	// InstanceRegistrationLimit bounds an app's instances'
	// registrations per client address per minute; zero takes the app
	// package's default (REG-8).
	InstanceRegistrationLimit int
	// GivenLimits bound how much given work begins in an hour (garam
	// ADR-0481 decision 16); a zero one takes the ADR's number.
	GivenLimits botrun.Limits
	// TurnWakes is where a request held on a chat turn waits for the turn
	// to be written. Nil holds each until its wait ends.
	TurnWakes *chat.TurnWakes
	// TurnArrivals is where a bot's held chat poll waits for a turn. Nil
	// leaves it to its interval.
	TurnArrivals *bot.Wakes
	// DeclarationWakes is where a held declarations poll waits for a
	// write to its record. Nil holds each poll until its recheck.
	DeclarationWakes *bot.Wakes
	// Availability judges and answers a bot's availability (ADR-0197);
	// nil serves the route unavailable and judges no report.
	Availability *bot.AvailabilityService
	// TokenURL is the token endpoint URL an operator's assertion names
	// as its audience, which operator.ParseTokenEndpoint read
	// (ADR-0102). Empty serves no assertion exchange.
	TokenURL string
	// Identity is the OIDC issuer (ADR-0141), and ServiceKeys are each
	// first-party service's public keys. The listener answers a service
	// principal that proves itself by one of them (ADR-0129): it
	// exchanges for the issuer's token for the policy service, and
	// introspects the tokens of the audience its service's name is.
	// Identity nil serves neither, and ServiceKeys nil authenticates no
	// principal. ServiceKeys is asked on every authentication.
	Identity    *identity.Issuer
	ServiceKeys identity.KeySource
	// Deployments are where the platform's apps run (ADR-0207). The
	// zero value registers none.
	Deployments app.Deployments
	// Feed holds the answer of a route that creates a bot until the
	// policy service holds its entity (ADR-0165). This process runs no
	// delivery loop, so the gate only reads the outbox that the loop of
	// `serve api` empties. Nil waits for nothing.
	Feed policyfeed.Gate
	// Suggestions tells the processes that answer reads what a bot
	// suggests its person says next (ADR-0423). Nil tells none.
	Suggestions chat.Announcer
	// Connections are the organizations' app connections a cluster's
	// connector is issued access tokens from (garam ADR-0344). Nil
	// answers that route unavailable.
	Connections *appconn.Service
	// Metrics is where the count of requests by how they authenticated
	// is registered (ADR-0100). Nil registers it nowhere.
	Metrics prometheus.Registerer
	// LiveChannel holds the live channels a cluster's connector opens
	// (garam root ADR-0338, ADR-0347). Nil serves no channel route.
	LiveChannel *livechannel.Hub
	// Now supplies the time a token and a grant are measured against on
	// every decision, so a test can move it across an expiry on an open
	// connection. Zero takes time.Now.
	Now func() time.Time
}

// NewMachineServer assembles the server `garam serve machine` runs:
// the generated router with its middleware and binding-error body,
// behind the listener machineServer builds. The caller sets the
// address and serves it.
func NewMachineServer(pool *pgxpool.Pool, cfg MachineConfig) (*http.Server, error) {
	obs := &observability{logger: cfg.Logger}
	requests, err := newMachineRequestCounter(cfg.Metrics)
	if err != nil {
		return nil, err
	}
	exchanges, err := newTokenExchangeCounter(cfg.Metrics)
	if err != nil {
		return nil, err
	}

	// The one token endpoint every assertion and registration names, as
	// configured and under the listener's issuer (ADR-0214).
	endpoint := operator.NewTokenEndpoint(cfg.TokenURL, string(cfg.Issuer))
	// An operator exchanges its key for tokens here (ADR-0102).
	operatorStore := operatorpg.New(pool)
	operators := operator.NewService(operatorStore, operator.Config{TokenEndpoint: endpoint})
	// A bot access token's start is backdated by tokenBackdate, and its
	// audience is an operator the organization registered (ADR-0100).
	recordStore := botpg.NewExecutionStore(pool)
	records, err := bot.NewRecordService(recordStore, recordStore, registeredOperators{operators: operatorStore},
		bot.RecordConfig{TokenLifetime: cfg.BotAccessTokenLifetime, Backdate: tokenBackdate, ServerRootPEM: cfg.ServerRoot, Now: cfg.Now})
	if err != nil {
		return nil, err
	}
	messageStore := messagepg.New(pool, cfg.SpaceKeys)
	messages, err := message.NewService(messageStore, cfg.Delivery)
	if err != nil {
		return nil, err
	}
	// Each hand-out is signed under a key the configured custodian
	// holds, valid for the lease ceiling the queue holds a claim to
	// (ADR-0101). With none configured the key is sealed under the
	// key-encryption key; with one, a key sealed before it still signs
	// until its replacement begins (ADR-0104).
	sealed := message.NewFileCustodian(cfg.Sealer)
	var keyring message.Keyring
	if cfg.SigningCustodian == nil {
		keyring, err = message.NewKeyring(messageStore, cfg.Issuer, cfg.Delivery, sealed)
	} else {
		keyring, err = message.NewKeyring(messageStore, cfg.Issuer, cfg.Delivery, cfg.SigningCustodian, sealed)
	}
	if err != nil {
		return nil, err
	}
	// Whether anyone is watching is read from the rows `serve api` writes
	// while it holds a stream, and a forwarded event is announced for
	// that process to deliver: garam cannot dial an adapter, so the
	// count travels on the poll this process answers, and no stream is
	// held here (ADR-0022).
	watches, err := watch.NewService(watchpg.New(pool), watchpg.NewRelay(pool), watch.Config{})
	if err != nil {
		return nil, err
	}

	// A lifecycle decision reads the caller's token dates and record
	// again, on the same clock.
	appStore := apppg.New(pool)
	own, err := ownHosts()
	if err != nil {
		return nil, err
	}
	botStore := botpg.New(pool, cfg.SpaceKeys).WithOwnHosts(own)
	recheck := machine.NewRecheck(identityRegistrations{operators: operatorStore, instances: appStore}, cfg.Now)
	// The listener notes how each request authenticated, and the issuing
	// routes what they issued (ADR-0109).
	evidence := machine.NewEvidence(machinepg.New(pool), evidenceWindow, cfg.Now)

	// An installation proves itself at the token endpoint and at
	// introspection, each by an assertion naming the issuer identifier.
	issuerID := ""
	if cfg.Identity != nil {
		issuerID = cfg.Identity.Identifier()
	}
	// No assertion names the token URL any more; it is still held to
	// end in the token path where service keys are set.
	if cfg.ServiceKeys != nil {
		if _, err := introspectionURL(cfg.TokenURL); err != nil {
			return nil, err
		}
	}
	// A registered app's keys are the database's, so they are served
	// whether or not the deployment sets service keys.
	identityStore := identitypg.New(pool)
	principals := identity.NewPrincipals(identity.PrincipalsConfig{
		Keys:          cfg.ServiceKeys,
		Issuer:        issuerID,
		TokenEndpoint: endpoint,
		Admitter:      identityStore,
		AppKeys:       identityStore,
		Now:           cfg.Now,
	})

	// The generated router matches before the middleware runs, so the
	// log line can name the route rather than the path. The last
	// middleware listed is the outermost, so recovery runs inside the
	// logging: a panic becomes the 500 the line reports rather than an
	// unwind that leaves no line at all. Confining an app's instance to
	// its routes is innermost, beside the handlers it guards. The slice
	// reaches the spec
	// operations alone; machineServer covers the rest of what this
	// server serves.
	authority := NewAuthorityService(pool, cfg.Decisions)
	instances := app.NewService(appStore, app.Config{Now: cfg.Now, TokenEndpoint: endpoint,
		RotationURLs:         clusterRouteURLs(cfg.TokenURL, string(cfg.Issuer), clusterRotationPath),
		WorkloadIdentityURLs: clusterRouteURLs(cfg.TokenURL, string(cfg.Issuer), connectionspec.WorkloadIdentityPath),
		RegistrationLimit:    cfg.InstanceRegistrationLimit})
	bots := bot.NewService(appStore, botStore, botStore, botStore, bot.Config{Now: cfg.Now,
		TokenEndpoint: endpoint, Wakes: cfg.DeclarationWakes, Decisions: cfg.Decisions,
		Availability: cfg.Availability, Deployments: cfg.Deployments, Installations: appStore,
		ServiceTokens: serviceTokens(cfg.Identity), Delegations: delegations(cfg.Identity), Runs: botrunpg.New(pool),
		GaramAudience: issuerID, TrustPolicies: botStore, Switches: botrecordpg.New(pool)})
	// One mux carries both specifications' routes: the machine
	// specification's, and cluster-connection's under its own prefix
	// with its own error body (ADR-0186).
	mux := http.NewServeMux()
	routes := machineapi.NewServer(records, operators, messages, watches,
		authority, recheck, newProofService(pool, cfg.Decisions, cfg.Now),
		newExecutionService(pool, cfg.Decisions, authority, cfg.Now),
		newAdmissionService(pool, authority, cfg.Now), keyring).
		WithCredentialAudit(auditpg.NewCredentialStore(pool)).
		WithSendPolicy(cfg.Decisions, recordStore, registrationpg.New(pool, cfg.SpaceKeys)).
		WithBotAvailability(cfg.Availability).
		WithBotRuns(botrunpg.New(pool), automationpg.New(cfg.SpaceKeys.Scoped(seal.Words))).
		WithGivenWork(givenWork(pool, cfg)).
		WithChatTurns(chatpg.New(pool, cfg.SpaceKeys).WithArrivals(cfg.TurnArrivals)).
		WithChatCards(chatpg.NewCards(cfg.SpaceKeys)).
		WithSuggestions(cfg.Suggestions).
		WithChatWorks(chatpg.NewWorks(cfg.SpaceKeys.Scoped(seal.Conversations), obs.logger), cfg.TurnWakes).
		WithFeed(cfg.Feed).
		WithIdentity(cfg.Identity, principals).
		WithInstances(instances, bots, dpop.NewVerifier(dpoppg.New(pool), cfg.Now), endpoint,
			string(cfg.Issuer))
	machinegen.HandlerWithOptions(
		routes,
		machinegen.StdHTTPServerOptions{
			BaseRouter: mux,
			Middlewares: []machinegen.MiddlewareFunc{machineapi.ConfineApps, machineapi.RecoverPanics,
				obs.logMachineRequests, countMachineRequests(requests), countTokenExchanges(exchanges), recordIssuances(evidence)},
			// A parameter the router cannot bind is refused before any
			// handler runs, so this is the only place the surface's own
			// error body reaches that refusal.
			ErrorHandlerFunc: machineapi.BindingError,
		})
	clusterConnection := machineapi.NewClusterConnection(instances, bots, endpoint)
	if cfg.Connections != nil {
		clusterConnection.WithConnections(cfg.Connections)
	}
	clusterConnection.WithDelegations(cfg.Identity, string(cfg.Issuer), auditpg.NewCredentialStore(pool))
	connectiongen.HandlerWithOptions(clusterConnection,
		connectiongen.StdHTTPServerOptions{
			BaseRouter: mux,
			Middlewares: []connectiongen.MiddlewareFunc{machineapi.RecoverPanics,
				obs.logMachineRequests, countMachineRequests(requests)},
			ErrorHandlerFunc: machineapi.ConnectionBindingError,
		})
	if cfg.LiveChannel != nil {
		// Outside the generated router and its middleware, whose
		// response writers would hide the connection the channel takes
		// over.
		mux.Handle(machineapi.ChannelRoute, machineapi.LiveChannel(cfg.LiveChannel))
	}
	handler := asking.Held(mux)
	return obs.machineServer(identityTokens{operators: operatorStore, bots: recordStore, instances: appStore}, evidence, cfg.Certificate, handler), nil
}

// serviceTokens is issuer as what signs a bot's token for an app's
// deployment, or nil where the listener holds none: a nil *Issuer in
// the interface would not read as absent.
func serviceTokens(issuer *identity.Issuer) bot.ServiceTokenIssuer {
	if issuer == nil {
		return nil
	}
	return issuer
}

// delegations is issuer as what signs a bot's token for its owner,
// nil where the process signs none.
func delegations(issuer *identity.Issuer) bot.DelegationIssuer {
	if issuer == nil {
		return nil
	}
	return issuer
}

// machineServer is the listener `serve machine` serves: server TLS
// (ADR-0040), the token check machine.NewServer puts around next, the
// bound on what one request may weigh, and recoverPanics outermost so a
// panic in any of them is answered rather than dropping the connection.
//
// The wrapping is assigned rather than passed in, because NewServer
// puts that check outside the handler it is given and the check runs
// per request too.
func (o *observability) machineServer(tokens machine.Tokens, evidence *machine.Evidence, certificate machine.ServerCertificate, next http.Handler) *http.Server {
	srv := machine.NewServer(tokens, evidence, certificate,
		otelhttp.NewHandler(next, serviceMachine))
	srv.Handler = o.recoverPanics(boundedBodies(srv.Handler))
	// A handshake that fails outright — a client that speaks no TLS
	// 1.3, or a certificate the listener cannot present — is reported
	// here rather than through a handler.
	srv.ErrorLog = slog.NewLogLogger(o.logger.Handler(), slog.LevelWarn)
	// The read deadline stays set while a handler runs and cancels its
	// request when it passes, so it is held past a message wait: at
	// requestReadTimeout a held claim or mailbox poll could be ended
	// inside its last read instead of answering 204.
	srv.ReadHeaderTimeout = requestReadTimeout
	srv.ReadTimeout = message.DefaultWait + requestReadTimeout
	return srv
}

// boundedBodies bounds each request's body before a decoder allocates
// for it: an instance's report at REP-6's bound, which its route
// answers 413 past, and every other at maxRequestBody.
func boundedBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxRequestBody)
		if r.URL.Path == machineapi.ReportPath {
			limit = bot.ReportMaxBytes
		}
		http.MaxBytesHandler(next, limit).ServeHTTP(w, r)
	})
}

// machineProbeHandler is what `serve machine` answers on the port
// beside its TLS one, because the listener above answers a probe on no
// route: what it serves is two specifications' operations.
// recoverPanics is outermost, as on every listener a serve command runs.
func (o *observability) machineProbeHandler(deps ...health.Dependency) http.Handler {
	mux := http.NewServeMux()
	health.Register(mux, deps...)
	return o.recoverPanics(mux)
}

// machineMetricsHandler is what `serve machine` answers on its metrics
// port: among them the count of requests by how they authenticated
// (ADR-0100, ADR-0426).
func (o *observability) machineMetricsHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", o.metricsHandler())
	return o.recoverPanics(mux)
}

// machineKeys is what `serve machine` serves TLS on. Each arrives as a
// file (ADR-0015), and every field is read before the listener opens.
type machineKeys struct {
	// listener is the certificate pair the machine listener presents,
	// held as its two paths so a replaced file is served on the next
	// connection (ADR-0040).
	listener *keyfile.Pair
	// sealer opens the key-encryption key the message signing keys are
	// sealed under (ADR-0104).
	sealer ca.Sealer
	// serverRoot is the garam root every machine identity pins garam
	// by (ADR-0040).
	serverRoot []byte
}

// machineKeyMaterial reads the key material into a machineKeys,
// refusing a start the listener could never have served a handshake
// from.
func machineKeyMaterial(certFile, keyFile, caKeyFile, serverRootFile string) (machineKeys, error) {
	if certFile == "" || keyFile == "" {
		return machineKeys{}, errorx.New(errorx.KindInvalidArgument,
			"GARAM_MACHINE_TLS_CERT_FILE and GARAM_MACHINE_TLS_KEY_FILE are required")
	}
	if serverRootFile == "" {
		return machineKeys{}, errorx.New(errorx.KindInvalidArgument,
			"GARAM_MACHINE_SERVER_ROOT_FILE is required: a bot pins the root that signed this listener (ADR-0040)")
	}
	sealer, err := ca.NewSealerFromKeyFile(caKeyFile)
	if err != nil {
		return machineKeys{}, errorx.Wrap(err, string(envCAKeyFile))
	}
	pair, err := keyfile.NewPair(certFile, keyFile)
	if err != nil {
		return machineKeys{}, errorx.Wrap(err, "machine listener certificate")
	}
	serverRoot, err := os.ReadFile(serverRootFile)
	if err != nil {
		return machineKeys{}, errorx.Wrap(err, string(envMachineServerRootFile), errorx.KindInvalidArgument)
	}
	// A root a bot cannot verify garam against reaches every bot
	// and works for none, so it is parsed here rather than handed on as
	// whatever the file held.
	if !x509.NewCertPool().AppendCertsFromPEM(serverRoot) {
		return machineKeys{}, errorx.New(errorx.KindInvalidArgument,
			"GARAM_MACHINE_SERVER_ROOT_FILE: no certificate in "+serverRootFile)
	}
	return machineKeys{listener: pair, sealer: sealer, serverRoot: serverRoot}, nil
}

// transitCustodian reads the Transit provider's configuration, and
// answers nil where the deployment sets none of it (ADR-0104), or names
// a key for the space keys and none for signing. Setting part of what
// reaches Transit is refused, so a deployment never runs believing its
// keys are there while garam seals them under the key-encryption key.
func transitCustodian() (message.Custodian, error) {
	if envOr(envTransitSigningKey, "") == "" && envOr(envTransitCoworkKey, "") != "" {
		return nil, nil
	}
	settings, err := transitSettings(envTransitSigningKey)
	if err != nil || settings == nil {
		return nil, err
	}
	custodian, err := transit.New(*settings)
	if err != nil {
		return nil, errorx.Wrap(err, "GARAM_TRANSIT_*")
	}
	return custodian, nil
}

// transitSettings reads how the Transit key that key names is reached,
// nil where the deployment sets none of it.
func transitSettings(key envName) (*transit.Settings, error) {
	settings := transit.Settings{
		Address:   envOr(envTransitAddr, ""),
		Namespace: envOr(envTransitNamespace, ""),
		CAFile:    envOr(envTransitCAFile, ""),
		TokenFile: envOr(envTransitTokenFile, ""),
		Key:       envOr(key, ""),
		Mount:     envOr(envTransitMount, ""),

		IdentityFile: envOr(envTransitIdentityFile, ""),
		AuthMount:    envOr(envTransitAuthMount, ""),
		AuthRole:     envOr(envTransitAuthRole, ""),
	}
	if settings.Address == "" {
		if settings != (transit.Settings{}) {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"GARAM_TRANSIT_* is set without GARAM_TRANSIT_ADDR, which turns the Transit provider on")
		}
		return nil, nil
	}
	if settings.CAFile == "" || (settings.TokenFile == "" && settings.IdentityFile == "") || settings.Key == "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"GARAM_TRANSIT_CA_FILE, "+string(key)+" and one of GARAM_TRANSIT_TOKEN_FILE and GARAM_TRANSIT_IDENTITY_FILE are required beside GARAM_TRANSIT_ADDR")
	}
	if settings.TokenFile != "" && settings.IdentityFile != "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"GARAM_TRANSIT_TOKEN_FILE and GARAM_TRANSIT_IDENTITY_FILE are two ways to hold the token; set one")
	}
	if settings.TokenFile != "" && (settings.AuthMount != "" || settings.AuthRole != "") {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"GARAM_TRANSIT_AUTH_MOUNT and GARAM_TRANSIT_AUTH_ROLE are set beside GARAM_TRANSIT_TOKEN_FILE, which logs in to nothing")
	}
	if settings.IdentityFile != "" && settings.AuthRole == "" {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"GARAM_TRANSIT_AUTH_ROLE is required beside GARAM_TRANSIT_IDENTITY_FILE")
	}
	return &settings, nil
}

// tokenBackdate is how far garam backdates a bot access token's issue
// time, so a token is usable at once on a peer or a database whose
// clock trails this process's. It moves the start alone.
const tokenBackdate = time.Minute

// givenWork starts the bots on what was given to them, where no switch
// holds them.
func givenWork(pool *pgxpool.Pool, cfg MachineConfig) *givenwork.Service {
	switches := botswitchpg.New(pool)
	holds := func(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error) {
		held, err := switches.Held(ctx, tx, keys, org, bot)
		return held != botswitch.HeldNone, err
	}
	return givenwork.New(
		botrunpg.New(pool).WithHolds(cfg.SpaceKeys, holds),
		taskpg.New(cfg.SpaceKeys.Scoped(seal.Tasks)).WithHolds(holds),
		cfg.GivenLimits).
		WithAutomations(automations(pool, cfg.SpaceKeys), chatpg.New(pool, cfg.SpaceKeys))
}

// automations are those of the clusters' bots, with the switches that
// hold them.
func automations(pool *pgxpool.Pool, keys *sealpg.KeySpace) *chatpg.Automations {
	return chatpg.NewAutomations(chatpg.New(pool, keys), automationpg.New(keys.Scoped(seal.Words)), chatSwitches{botswitchpg.New(pool)})
}

// mayChat asks the policy service whether a person may chat with a bot.
func mayChat(decisions policydecision.Service) func(ctx context.Context, who, bot grn.GRN) (bool, error) {
	return func(ctx context.Context, who, bot grn.GRN) (bool, error) {
		d, err := decisions.Evaluate(ctx, policydecision.Question{Subject: who, Action: org.ActionBotChat, Resource: bot})
		if err != nil {
			return false, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		return d.Allowed, nil
	}
}

// chatSwitches are the switches, with whether a bot is on a
// subscription, which holds it as one that is off.
type chatSwitches struct{ *botswitchpg.Store }

func (chatSwitches) OnSubscription(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error) {
	return botpg.OnSubscriptionIn(ctx, tx, keys, org, bot)
}
