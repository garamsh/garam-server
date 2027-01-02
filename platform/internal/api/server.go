// Package api implements the OpenAPI ServerInterface generated into
// the top-level api package (imported as apigen). Handlers enforce
// authentication via the session cookie and org-scoped authorization
// through the policydecision service, which asks the policy service;
// this package never imports the engine.
package api

import (
	"cmp"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	"github.com/garamsh/garam-server/platform/internal/lapsing"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/preview"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam-server/platform/internal/watch"
)

// Config tunes the HTTP layer.
type Config struct {
	// SessionTTL is the lifetime of an issued session.
	SessionTTL time.Duration
	// CookieSecure marks cookies Secure. Disable only for local dev
	// over plain HTTP.
	CookieSecure bool
	// OwnHosts are garam's own hosts, whose servers a Listed
	// organization's bots may name (bot.Reach.Own).
	OwnHosts []string
	// Deployments are where the platform's apps run, and Installations
	// answers which an organization has installed: what a bot's named
	// service is filled from (ADR-0431 decision 5). Empty and nil offer
	// no service.
	Deployments   app.Deployments
	Installations app.LiveInstallations
	// TokenURL is the machine listener's token endpoint URL, which
	// operator.ParseTokenEndpoint read: what an issued key's assertions
	// name as their audience (ADR-0102). Empty issues no key.
	TokenURL string
	// Connection is where an instance's connector reaches garam, answered
	// beside each registration token so the person registering a cluster
	// can hand it to the connector (garam#2996). Nil answers none.
	Connection *apigen.InstanceConnection
	// Proxies are the proxies in front of this process whose
	// `X-Forwarded-For` names the client. Empty, the connection's peer
	// is the client (ADR-0353).
	Proxies Proxies
	// OrgReadsAtOnce is how many organizations' parts of lists the
	// process reads at once, which the composition root keeps under the
	// database pool's size. Zero is as many as one request reads.
	OrgReadsAtOnce int
	// DefaultEngine is the engine a new bot is made with where its maker
	// names none, which bot.ParseEngine read. Empty is bot.DefaultEngine.
	DefaultEngine string
}

// Server implements apigen.ServerInterface.
type Server struct {
	// changes records what writes no table of the platform's.
	changes orgchange.Record
	numbers orgchange.Numbering

	// policyChecks bounds the policy checks one person asks a minute.
	policyChecks *operator.Limiter
	users        user.Store
	orgs         org.Store
	bots         bot.Store
	operators    operator.Store
	watches      watch.Service
	sessions     authn.SessionStore
	// appTokens verifies a provider's ID token at the app's sign-in, by
	// provider name.
	appTokens map[string]*authn.AppTokens
	// appleNotices reads what Apple tells of a person's Apple Account, nil
	// where garam does not sign in with Apple.
	appleNotices *authn.AppleNotices
	accounts     account.Store
	// orgExports is nil where the server keeps no files.
	orgExports orgexport.Service
	// staffGrants is nil where this garam offers its staff no access.
	staffGrants staffaccess.Grants
	// staffReading is nil where no account is staff.
	staffReading *StaffReading
	// photos is nil where the server keeps none.
	photos photo.Service
	// photoUploads takes new photos; false refuses one.
	photoUploads bool
	// accountDeletion takes requests to delete an account; false refuses
	// them, and still keeps an account whose deletion was asked for.
	accountDeletion bool
	// remote is nil where the routes of a person's devices are not served.
	remote      *remoteDevices
	states      authn.OAuthStateStore
	credentials authn.PasswordCredentialStore
	attempts    authn.PasswordAttemptStore
	// signIns says which account each way to sign in leads to (garam
	// ADR-0421).
	signIns authn.SignInStore
	// signUps bounds the sign-ups that present no invitation
	// (ADR-0353); nil refuses them.
	signUps authn.SignUpAttemptStore
	// emailSignUp mails the codes that prove an address (garam ADR-0421);
	// nil mails none.
	emailSignUp *EmailSignUp
	// knownBrowsers are those a person signed in on with a password; nil
	// knows none.
	knownBrowsers authn.KnownBrowserStore
	// mail mails an invitation (ADR-0359); nil sends none.
	mail *InvitationMail
	// held keeps the proven sign-ins that wait for their person, and grants
	// what a provider takes to end garam's access (garam ADR-0462).
	held      authn.HeldSignInStore
	grants    authn.SignInGrantStore
	providers map[string]authn.Provider
	decisions policydecision.Service
	authority operator.AuthorityService
	// availability answers a bot's availability (ADR-0197); nil answers
	// the route unavailable.
	availability *bot.AvailabilityService
	usage        bot.UsageStore
	// plugins lists workspace plugins and resolves their tags
	// (garam-bot ADR 0098); nil answers its routes unavailable.
	plugins *botplugin.Service
	// trustPolicies keeps each organization's trusted signers
	// (DECL-17); nil answers its routes unavailable.
	trustPolicies bot.TrustPolicyStore
	registrations registration.Store
	// seats keeps the seats of members' bots (ADR-0393); nil answers
	// their routes unavailable.
	seats seat.Store
	// botRecords holds a person's own bots and every bot's switch, and
	// botPlaces where an organization's declared bot is placed
	// (ADR-0368); nil serves neither.
	botRecords botrecord.Store
	botPlaces  BotPlaces
	// webhooks serves the webhooks of people's automations (garam
	// ADR-0428); nil answers their routes unavailable.
	webhooks *Webhooks
	products product.Store
	chats    chat.Store
	// cards keeps the cards of bots' chats (ADR-0432); nil answers their
	// routes unavailable.
	cards chat.Cards
	// suggested is what this process was told a person might say next
	// (ADR-0423); nil shows none.
	suggested *chat.Suggestions
	// suggesting tells the other processes a chat's is gone; nil tells
	// none.
	suggesting chat.Announcer
	orgEvents  orgevent.Store
	presences  presence.Store
	// contacts answers whom a member or a bot can write to (ADR-0394),
	// and contactSearches bounds each caller's searches; nil answers
	// those routes unavailable.
	contacts        *contact.Service
	contactSearches *operator.Limiter
	// mailbox is the queue a cluster's bot reads beside its mail; nil
	// leaves it out of the list.
	mailbox message.Mailbox
	// teamMail keeps the mail of teams; nil answers its routes
	// unavailable, and leaves receivedBy out of what is answered.
	teamMail       *teammail.Service
	directMessages directmessage.Store
	// presenceStream is what streamPresence follows, nil where the
	// server follows none.
	presenceStream *presenceStream
	// works are the works of chat turns, nil where the server keeps none.
	works  *workViews
	cowork document.NodeStore
	// tasks keeps the base's tasks (ADR-0467); nil answers their routes
	// unavailable.
	tasks task.Repository
	// taskBrings bounds whom each bot brings into tasks an hour.
	taskBrings *operator.Limiter
	// draftKeys answers the keys of ADR-0440; nil answers their route
	// unavailable.
	draftKeys document.DraftKeys
	// skills keeps organizations' skills (ADR-0429); nil answers their
	// routes unavailable.
	skills skill.Store
	// services keeps which services an organization has off; nil has
	// every one on.
	services orgservice.Store
	// erasing asks the services as an organization is deleted.
	erasing ErasingServices
	// reached is each service the server can ask of, by its name.
	reached map[string]orgservice.Service
	// catalog is garam's list of public skills; nil answers its routes
	// as unavailable.
	catalog *skill.Catalog
	// titles holds the pages' titles a status names.
	titles pageTitles
	// orgReadWithin is the time one organization of a list has, zero for
	// orgReadTime.
	orgReadWithin time.Duration
	// orgReads holds a turn for each part of a list being read
	// (Config.OrgReadsAtOnce).
	orgReads chan struct{}
	// coworkEdits writes the bots' edits of pages, those sent together as
	// one (ADR-0380).
	coworkEdits *document.Batcher
	// live and liveFeed edit and follow pages and canvases as Yjs state
	// (ADR-0338); nil answers those routes unavailable.
	live     document.LiveStore
	liveFeed document.LiveFeed
	// cursorSent counts what each person and connection sends of their
	// place, and cursorMay holds for a moment whether they may (ADR-0428).
	cursorSent *lapsing.Map[int]
	cursorMay  *lapsing.Map[cursorAnswer]
	market     product.Market
	cfg        Config
	// keysPerOperator and keysPerProcess bound the keys this process
	// issues (ADR-0102).
	keysPerOperator *operator.Limiter
	keysPerProcess  *operator.Limiter
	// credentialAudit reads machine credential events (ADR-0114); nil
	// answers that read unavailable.
	credentialAudit CredentialAudit
	// credentialRecorder records a refused use of a delegated token
	// (ADR-0374); nil records none.
	credentialRecorder CredentialRecorder
	// eventAudit reads the send and change events (ADR-0201); nil
	// answers those reads unavailable.
	eventAudit EventAudit
	// emailRecipients keeps who has which address of bots' email, and
	// emailDomains connects domains at the mail service, nil where the
	// deployment has none (ADR-0476).
	emailRecipients *agentemail.Recipients
	// emailOutbound takes what bots send, nil where the deployment
	// sends none.
	emailOutbound *agentemail.Outbound
	emailReading  agentemail.Reading
	emailDomains  *agentemail.Service
	// devices keeps device sign-ins (ADR-0120); nil answers the device
	// grant unavailable.
	devices authn.DeviceStore
	// issuer is garam as an OIDC issuer (ADR-0141); nil registers none
	// of its three operations, which then answer as an unknown path.
	issuer *identity.Issuer
	// runs are the runs of the bots of organizations (ADR-0475); nil
	// answers their routes unavailable and keeps a registered bot's own
	// credential accepted, as before there were runs.
	runs botrun.Holder
	// desk starts a registered bot on what was given to it.
	desk *givenwork.Desk
	// switches turn off what clusters' bots start by themselves.
	switches botswitch.Store
	// automations are what people have clusters' bots do at set times.
	automations automation.Store
	// waits are what clusters' bots wait for.
	waits botwait.Store
	// feed holds a membership change's answer until the policy service
	// has applied its role links (ADR-0146); nil waits for nothing.
	feed policyfeed.Gate
	// fence holds a change of an organization to what was asked about it
	// (ADR-0473); nil holds it to nothing but the lock.
	fence *orgfence.Fence
	// policyRelay relays role links, guardrails and permits to the
	// policy service (ADR-0169). Nil answers those endpoints as
	// unavailable.
	policyRelay policyrelay.Service
	// memberships reads a change of who is in what before it is made.
	memberships memberships
	// accessLog is what an organization's access log is read from; nil
	// answers its route unavailable.
	accessLog *AccessLog
	// routes is the server's own, which an undoing asks for the reverse.
	routes http.Handler
	// keptSecrets holds what waits for a person to take.
	keptSecrets keptsecret.Store
	// apps keeps the app system's records (ADR-0192); nil answers its
	// routes unavailable.
	apps *appStores
	// connections keeps an organization's app connections (ADR 0342);
	// nil answers their routes unavailable.
	connections     *connection.Service
	connectionAsks  *connection.Asks
	connectionCalls *connection.Calls
	// slackLinks links members to their accounts in Slack (ADR-0478); nil
	// is a garam with no Slack app.
	slackLinks *slackapp.Links
	// slackChannels names the channels a call is for; nil as slackLinks.
	slackChannels *slackapp.Channels
	// slackCalls lists the calls of bots from Slack; nil as slackLinks.
	slackCalls SlackCalls
	// liveCalls sends a workspace call on a bot's live channel (ADR
	// 0347); nil answers the workspace routes 503 bot_not_connected.
	liveCalls preview.Sender
	// previewHost is the host previews are served below, and
	// previewSessions the sessions they are opened in (garam root
	// ADR-0343); empty answers no preview address.
	previewHost     string
	previewSessions *preview.Sessions
	// loginStarts and deviceStarts bound how often one client starts a
	// sign-in of each kind (ADR-0426).
	loginStarts, deviceStarts startBounds
}

// Compile-time check that Server satisfies the generated interface.
var _ apigen.ServerInterface = (*Server)(nil)

// defaultEngine is the engine a new bot is made with where its maker
// names none.
func (s *Server) defaultEngine() string {
	return cmp.Or(s.cfg.DefaultEngine, bot.DefaultEngine)
}

// NewServer constructs the API server. providers are keyed by their
// Name; unknown provider paths 404 without the providers knowing.
func NewServer(users user.Store, orgs org.Store, bots bot.Store, operators operator.Store, watches watch.Service, sessions authn.SessionStore, states authn.OAuthStateStore, credentials authn.PasswordCredentialStore, attempts authn.PasswordAttemptStore, providers []authn.Provider, decisions policydecision.Service, authority operator.AuthorityService, cfg Config) *Server {
	byName := make(map[string]authn.Provider, len(providers))
	for _, p := range providers {
		byName[p.Name()] = p
	}
	return &Server{
		policyChecks: newPolicyCheckLimiter(), taskBrings: newTaskBound(), users: users, orgs: orgs, bots: bots, operators: operators, watches: watches, sessions: sessions, states: states, credentials: credentials, attempts: attempts, providers: byName, decisions: asking.Service(decisions), authority: authority, cfg: cfg,
		orgReads:    make(chan struct{}, cmp.Or(cfg.OrgReadsAtOnce, orgsAtOnce)),
		loginStarts: newStartBounds(time.Now), deviceStarts: newStartBounds(time.Now),
		keysPerOperator: operator.NewLimiter(operator.LimiterConfig{Limit: operator.KeyIssuancesPerOperator,
			Window: operator.KeyIssuanceWindow, MaxKeys: operator.TrackedClients}),
		keysPerProcess: operator.NewLimiter(operator.LimiterConfig{Limit: operator.KeyIssuancesPerProcess,
			Window: operator.KeyIssuanceWindow, MaxKeys: 1}),
	}
}
