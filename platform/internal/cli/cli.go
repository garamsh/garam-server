// Package cli owns the cobra command tree for the garam server binary
// (ADR-0003, ADR-0017): `serve api`, `serve machine`, `migrate`,
// `probe`, `cowork` and `adapter`. The user commands a person signs in
// with are garam-cli's (ADR-0132). Commands are constructed here;
// cmd/garam only executes the root.
//
// `adapter` is the one command that serves nothing and connects
// outward: the delivery loop docs/architecture/adapter.md specifies,
// run beside one bot by whoever deploys that bot.
//
// Every serve command answers the two probes internal/health mounts —
// liveness and readiness — on a listener that asks for no credential:
// the api's own HTTP port, and a port of its own for `serve machine`,
// whose listener serves no probe route.
//
// Configuration is entirely via environment variables:
//
//	GARAM_DATABASE_URL     postgres connection string (required)
//	GARAM_MIGRATIONS_DIR   migrations directory (default "migrations")
//	GARAM_HTTP_ADDR        api listen address (default ":8080")
//	GARAM_SESSION_TTL      session lifetime (default "168h")
//	GARAM_COOKIE_SECURE    mark cookies Secure (default true); accepts
//	                       what strconv.ParseBool does and refuses the
//	                       rest rather than falling back
//	GARAM_API_TRUSTED_PROXIES  comma-separated addresses and CIDR
//	                       ranges of the HTTP proxies in front of serve
//	                       api (the site, the console and what fronts
//	                       them); from a peer in the list the rightmost
//	                       X-Forwarded-For address no listed proxy holds
//	                       is the client a sign-up and a failed sign-in
//	                       are counted against
//	                       (default: none, the peer is the client;
//	                       ADR-0353)
//	GARAM_API_EDGE_PROXIES  the same of a service in front of those,
//	                       which others send through too: one of them is
//	                       passed once, and the address before it is the
//	                       client whatever list holds it (default: none;
//	                       ADR-0415)
//	GOOGLE_CLIENT_ID       Google OAuth client ID (optional; both
//	                       credentials or neither — unset, the google
//	                       provider is not registered)
//	GOOGLE_CLIENT_SECRET   Google OAuth client secret (optional)
//	GOOGLE_REDIRECT_URL    OAuth callback URL
//	GOOGLE_APP_CLIENT_IDS  comma-separated client ids, beside
//	                       GOOGLE_CLIENT_ID, whose ID tokens garam's own
//	                       app may sign in with (ADR-0452; only where
//	                       google is configured)
//	APPLE_CLIENT_ID        Sign in with Apple Services ID (optional; it,
//	                       APPLE_TEAM_ID, APPLE_KEY_ID,
//	                       APPLE_PRIVATE_KEY_FILE and APPLE_REDIRECT_URL
//	                       are set together or not at all — unset, the
//	                       apple provider is not registered)
//	APPLE_TEAM_ID          Apple developer team ID
//	APPLE_KEY_ID           ID of the Sign in with Apple key
//	APPLE_PRIVATE_KEY_FILE that key's .p8 file, readable by its owner
//	                       alone (ADR-0015)
//	APPLE_REDIRECT_URL     its callback URL, registered as the Services
//	                       ID's return URL
//	APPLE_APP_CLIENT_ID    the iPhone app's bundle id, whose ID tokens it
//	                       may sign in with (ADR-0452; only where apple
//	                       is configured — unset, the app has no Sign in
//	                       with Apple)
//	GARAM_MACHINE_ADDR     machine listener address (default ":8443")
//	GARAM_MACHINE_HEALTH_ADDR  serve machine's probe listen address
//	                       (default ":8444"); the machine listener
//	                       itself serves no probe route
//	GARAM_METRICS_ADDR     where serve api answers /metrics and its two
//	                       probes, and serve machine /metrics (default
//	                       ":9090"); no request port answers /metrics
//	GARAM_MACHINE_TLS_CERT_FILE  the listener's own certificate, PEM
//	                       (required for serve machine)
//	GARAM_MACHINE_TLS_KEY_FILE   its private key, PEM, readable by its
//	                       owner alone (required for serve machine).
//	                       Both files are re-read per handshake, so a
//	                       replaced pair is served without a restart
//	GARAM_MACHINE_TRUSTED_PROXIES  comma-separated addresses and CIDR
//	                       ranges of the L4 proxies in front of serve
//	                       machine; a peer in the list must open with a
//	                       PROXY protocol header, whose source becomes
//	                       the client address, and any other peer must
//	                       not send one (default: none, ADR-0200)
//	GARAM_MACHINE_SERVER_ROOT_FILE  the garam server root that signed the
//	                       pair above, PEM, answered beside every bot
//	                       token garam issues
//	                       (required for serve machine)
//	GARAM_CA_KEY_FILE      hex-encoded key-encryption key the message
//	                       signing keys are sealed under, readable by its
//	                       owner alone (required for serve machine)
//	GARAM_COWORK_DEV_KEY_FILE  hex-encoded key serve api, serve
//	                       machine and garam cowork wrap the space keys
//	                       under in development and tests, readable by
//	                       its owner alone. Exactly one of it and
//	                       GARAM_TRANSIT_ADDR is required (ADR-0379)
//	GARAM_COWORK_SEALING   whether serve api seals the rows written
//	                       before the sealing, or under an older space
//	                       key (default true). False until no release
//	                       from before the sealing is left; what is
//	                       written is sealed either way (ADR-0379)
//	GARAM_SEAL_WORDS       whether what bots are told and the words
//	                       of an order are written sealed (serve api,
//	                       serve machine and garam cowork, default
//	                       false). True once every server reads the
//	                       sealed form, and the same for all of them
//	                       (ADR-0479)
//	GARAM_ACCOUNT_DELETION  whether serve api takes a person's request
//	                       to delete their account (default false, garam
//	                       ADR-0420). One that was asked for is read,
//	                       taken back and carried out either way
//	GARAM_ORG_EXPORTS      whether an owner may prepare and download the
//	                       company's data (default false, ADR-0479).
//	                       What was prepared is deleted at its time
//	                       either way
//	GARAM_STAFF_READERS    the GRNs, with commas between them, of the
//	                       accounts that are garam's staff, who read what
//	                       an owner allowed (optional for serve api, and
//	                       read by garam cowork; ADR-0479). Unset, they
//	                       have no route and no owner is offered it. serve
//	                       api does not start with it while a row is in
//	                       plaintext, and garam cowork unseal is refused
//	GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE  hex-encoded key the
//	                       organizations' plugin registry credentials
//	                       are sealed under, readable by its owner alone
//	                       and never GARAM_CA_KEY_FILE's (ADR 0335;
//	                       optional for serve api — unset, registries
//	                       are read anonymously and a credential is
//	                       refused)
//	GARAM_CONNECTION_PROVIDERS_FILE  JSON naming the OAuth providers an
//	                       organization may connect an app from and the
//	                       redirect URL they send the browser back to
//	                       (ADR 0342; optional for serve api and serve
//	                       machine — unset, no app connection is offered
//	                       and its routes, a connector's token request
//	                       among them, answer 503)
//	GARAM_CONNECTION_KEY_FILE  hex-encoded key the organizations' app
//	                       connection tokens are sealed under, readable
//	                       by its owner alone and neither
//	                       GARAM_CA_KEY_FILE's nor the registry
//	                       credentials' (ADR 0342; unset, a connection
//	                       is neither made nor used)
//	GARAM_TRANSIT_ADDR     https base URL of the OpenBao or Vault that
//	                       wraps the space keys (ADR-0379; required
//	                       unless GARAM_COWORK_DEV_KEY_FILE is set) and
//	                       may hold the message signing keys (ADR-0104).
//	                       Set, the CA file, the Cowork key and one of
//	                       the token file and the identity file are
//	                       required; unset, none of GARAM_TRANSIT_* may
//	                       be
//	GARAM_TRANSIT_NAMESPACE  the OpenBao namespace the mounts are in,
//	                       sent with every login, renewal and call
//	                       (unset, none is sent: the root namespace)
//	GARAM_TRANSIT_CA_FILE  the PEM root OpenBao's certificate is verified
//	                       against; the system roots are not consulted
//	GARAM_TRANSIT_TOKEN_FILE  the token garam presents to OpenBao,
//	                       readable by its owner alone and read on every
//	                       call; what writes and renews it is the
//	                       deployment's. Not with the identity file
//	GARAM_TRANSIT_IDENTITY_FILE  the workload identity token garam logs
//	                       in to OpenBao with, readable by its owner
//	                       and its group alone and read at each login;
//	                       garam holds the OpenBao token in memory and
//	                       renews it itself (ADR-0152, ADR-0379). Needs
//	                       GARAM_TRANSIT_AUTH_ROLE
//	GARAM_TRANSIT_AUTH_MOUNT  the mount of the JWT or Kubernetes auth
//	                       method (default "jwt"); with the identity file
//	                       only
//	GARAM_TRANSIT_AUTH_ROLE  the auth role garam logs in as; with the
//	                       identity file only
//	GARAM_TRANSIT_SIGNING_KEY  the ecdsa-p256 Transit key messages are
//	                       signed under (optional for serve machine —
//	                       unset, the signing keys are sealed under
//	                       GARAM_CA_KEY_FILE)
//	GARAM_TRANSIT_COWORK_KEY  the aes256-gcm96 Transit key the space
//	                       keys that seal the Cowork, the chats and the
//	                       mail are wrapped under (ADR-0379; serve api,
//	                       serve machine and garam cowork)
//	GARAM_TRANSIT_MOUNT    the Transit mount (default "transit")
//	GARAM_MACHINE_TOKEN_URL  absolute https URL of the machine listener's
//	                       /oauth/token, which an operator's assertion
//	                       names as its audience, beside the endpoint
//	                       under GARAM_MACHINE_ISSUER (ADR-0214;
//	                       optional for serve api and serve machine —
//	                       unset, no key is issued and the exchange
//	                       answers 503)
//	GARAM_BOT_ACCESS_TOKEN_LIFETIME  how long a bot access token garam mints is
//	                       accepted (default "1h"; internal/bot bounds
//	                       it to 20m-24h)
//	GARAM_ADAPTER_AGENT    GRN of the bot the adapter carries messages
//	                       for, which the gateway serves it under too
//	                       (required for adapter)
//	GARAM_ADAPTER_MACHINE_URL  base URL of the machine listener it claims
//	                       from (required for adapter)
//	GARAM_ADAPTER_GATEWAY_URL  base URL of the bot platform's gateway
//	                       (default "http://127.0.0.1:8080")
//	GARAM_ADAPTER_TOKEN_FILE  the bot access token garam accepts, read before
//	                       every call to garam (required for adapter)
//	GARAM_ADAPTER_CONTROL_TOKEN_FILE  the token the lifecycle authority
//	                       accepts, read before every call to it
//	                       (required for adapter)
//	GARAM_ADAPTER_SERVER_ROOT_FILE  the garam server root the listener is
//	                       verified against, PEM (required for adapter)
//	GARAM_ADAPTER_CONTROL_URL  https base URL of the lifecycle authority
//	                       the adapter activates through (ADR-0084;
//	                       required, with the next two)
//	GARAM_ADAPTER_CONTROL_ROOT_FILE  the root that authority's serving
//	                       certificate chains to, PEM (with the URL)
//	GARAM_ADAPTER_PLACEMENT_TOKEN_FILE  the mounted placement token,
//	                       read afresh on each activation (with the URL)
//	GARAM_ADAPTER_OUTBOX_DIR  the runtime's outbox directory, whose
//	                       replies the adapter forwards (required for
//	                       adapter)
//	GARAM_ADAPTER_SIGN_MESSAGES  forward garam's signature beside each
//	                       message (default false; accepts what
//	                       strconv.ParseBool does). Turned on only once
//	                       the runtime is v0.4.0 or later and
//	                       trusts garam's issuer (docs/architecture/
//	                       adapter.md §Foreign facts this rests on)
//	GARAM_POLICY_ADDR      the policy service's gRPC address (optional;
//	                       unset, serve api runs no delivery loop and
//	                       the other three names are not read). Set, it
//	                       requires the three below
//	GARAM_POLICY_CA_FILE   the PEM root the service's certificate is
//	                       verified against
//	GARAM_POLICY_SIGNING_KEY_FILE  the platform's RSA private key, PEM,
//	                       readable by its owner alone, which signs the
//	                       token of each call (docs/architecture/
//	                       authz.md §Delivery)
//	GARAM_POLICY_TOKEN_ISSUER  the iss of those tokens, which the
//	                       service's POLICY_TOKEN_ISSUER names
//	GARAM_IDENTITY_ISSUER  the iss of the OIDC issuer's tokens; where
//	                       both it and GARAM_POLICY_TOKEN_ISSUER are
//	                       set they are the same, or start-up fails
//	GARAM_IDENTITY_CLIENTS  the public clients the issuer signs in by
//	                       the authorization code with PKCE, a JSON
//	                       list of {id, kind web or native,
//	                       redirectUris, inApp}; inApp is native only and
//	                       lets the client sign a person in from its own
//	                       screens (serve api)
//	GARAM_IDENTITY_SERVICE_KEYS_FILE  each first-party service's
//	                       public keys, JSON, by service name, at most
//	                       two each, re-read on every authentication
//	                       (serve machine)
//	GARAM_APP_DEPLOYMENTS  where the platform's apps run, JSON, by
//	                       app slug, each a server URL, the audience of
//	                       its tokens, its level and the scope a bot's
//	                       service is filled with (serve api and serve
//	                       machine)
//	GARAM_IDENTITY_SERVICE_JWKS_URLS  where each platform app publishes
//	                       its public keys, a JSON object from its slug
//	                       to an https URL; a slug named here is read
//	                       from the URL and not the file (serve machine)
package cli

import (
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/errorx"
)

// NewRootCommand constructs the garam command tree.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "garam",
		Short: "garam is the workflow management core: identity, orgs, authorization",
		// cmd/garam prints what Execute returns, so cobra printing it
		// as well is the same line twice. The caller's is the one kept,
		// because it goes through the logger the process already writes
		// its other lines with.
		SilenceErrors: true,
	}
	root.AddCommand(newServeCommand(), newMigrateCommand(), newProbeCommand(),
		newAdapterCommand(), newRetireMessageSigningKeyCommand(),
		newInstallationCommand(),
		newPolicyFeedCommand(), newBootstrapOwnerCommand(), newMailCommand(),
		newAccountDeletionCommand(), newEmailCommand(),
		newAppCommand(), newCoworkCommand())
	silenceUsageOnRun(root)
	return root
}

// silenceUsageOnRun stops a command that fails while running from
// printing its usage block, and leaves the block on one that fails
// before it runs. A command in a crash loop writes its usage text to
// the container log on every restart, and "how is this invoked" answers
// a bad flag rather than an unreadable GARAM_COOKIE_SECURE.
//
// cobra runs ValidateRequiredFlags after every hook, so the line goes
// inside RunE: from a hook it would silence a command missing a
// required flag, which is a usage error and keeps its block.
func silenceUsageOnRun(cmd *cobra.Command) {
	for _, child := range cmd.Commands() {
		silenceUsageOnRun(child)
	}
	run := cmd.RunE
	if run == nil {
		return
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		c.SilenceUsage = true
		return run(c, args)
	}
}

// newServeCommand constructs the serve parent command.
func newServeCommand() *cobra.Command {
	serve := &cobra.Command{
		Use:   "serve",
		Short: "Run a garam server",
	}
	serve.AddCommand(newServeAPICommand(), newServeMachineCommand())
	return serve
}

// envName is the name of an environment variable garam reads. Every
// name the module reads is declared below and reaches os.Getenv from
// there, so the set is enumerable from these declarations rather than
// from the spelling of the calls that read them:
// `make -C deploy/charts chart-render` reads this block, and a wrapper
// around envOr cannot shrink what that check covers.
type envName string

// The environment garam reads. What a deployment must set is described
// in deploy/charts/garam/README.md; this block is the set that README
// is checked against.
const (
	envDatabaseURL               envName = "GARAM_DATABASE_URL"
	envMigrationsDir             envName = "GARAM_MIGRATIONS_DIR"
	envHTTPAddr                  envName = "GARAM_HTTP_ADDR"
	envSessionTTL                envName = "GARAM_SESSION_TTL"
	envCookieSecure              envName = "GARAM_COOKIE_SECURE"
	envAPITrustedProxies         envName = "GARAM_API_TRUSTED_PROXIES"
	envAPIEdgeProxies            envName = "GARAM_API_EDGE_PROXIES"
	envGoogleClientID            envName = "GOOGLE_CLIENT_ID"
	envGoogleClientSecret        envName = "GOOGLE_CLIENT_SECRET"
	envGoogleRedirectURL         envName = "GOOGLE_REDIRECT_URL"
	envAppleClientID             envName = "APPLE_CLIENT_ID"
	envAppleTeamID               envName = "APPLE_TEAM_ID"
	envAppleKeyID                envName = "APPLE_KEY_ID"
	envApplePrivateKeyFile       envName = "APPLE_PRIVATE_KEY_FILE"
	envAppleRedirectURL          envName = "APPLE_REDIRECT_URL"
	envAppleAppClientID          envName = "APPLE_APP_CLIENT_ID"
	envGoogleAppClientIDs        envName = "GOOGLE_APP_CLIENT_IDS"
	envCAKeyFile                 envName = "GARAM_CA_KEY_FILE"
	envCoworkDevKeyFile          envName = "GARAM_COWORK_DEV_KEY_FILE"
	envCoworkSealing             envName = "GARAM_COWORK_SEALING"
	envSealWords                 envName = "GARAM_SEAL_WORDS"
	envCoworkS3Endpoint          envName = "GARAM_COWORK_S3_ENDPOINT"
	envCoworkS3Region            envName = "GARAM_COWORK_S3_REGION"
	envCoworkS3Bucket            envName = "GARAM_COWORK_S3_BUCKET"
	envCoworkS3Prefix            envName = "GARAM_COWORK_S3_PREFIX"
	envCoworkS3AccessKeyFile     envName = "GARAM_COWORK_S3_ACCESS_KEY_FILE"
	envCoworkS3SecretKeyFile     envName = "GARAM_COWORK_S3_SECRET_KEY_FILE"
	envCoworkFileLimit           envName = "GARAM_COWORK_FILE_LIMIT"
	envCoworkFilesLimit          envName = "GARAM_COWORK_FILES_LIMIT"
	envCoworkFileKeep            envName = "GARAM_COWORK_FILE_KEEP"
	envOrgExportsLimit           envName = "GARAM_ORG_EXPORTS_LIMIT"
	envBotAccessTokenLifetime    envName = "GARAM_BOT_ACCESS_TOKEN_LIFETIME"
	envInstanceRegistrationLimit envName = "GARAM_INSTANCE_REGISTRATION_LIMIT"
	envConnectionCallLimit       envName = "GARAM_CONNECTION_CALL_LIMIT"
	envGivenOrgLimit             envName = "GARAM_GIVEN_WORK_PER_ORG"
	envGivenBotLimit             envName = "GARAM_GIVEN_WORK_PER_BOT"
	envGivenAskerLimit           envName = "GARAM_GIVEN_WORK_PER_ASKER"
	envSlackCallLimit            envName = "GARAM_SLACK_CALLS_PER_WORKSPACE"
	envPluginRegistryPrefix      envName = "GARAM_PLUGIN_REGISTRY_PREFIX"
	envPluginRegistryKeyFile     envName = "GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE"
	envConnectionProvidersFile   envName = "GARAM_CONNECTION_PROVIDERS_FILE"
	envConnectionKeyFile         envName = "GARAM_CONNECTION_KEY_FILE"
	envSkillCatalogURL           envName = "GARAM_SKILL_CATALOG_URL"
	envMailSMTPHost              envName = "GARAM_MAIL_SMTP_HOST"
	envMailSMTPPort              envName = "GARAM_MAIL_SMTP_PORT"
	envMailSMTPUsername          envName = "GARAM_MAIL_SMTP_USERNAME"
	envMailSMTPPassword          envName = "GARAM_MAIL_SMTP_PASSWORD"
	envMailSMTPPasswordFile      envName = "GARAM_MAIL_SMTP_PASSWORD_FILE"
	envMailFrom                  envName = "GARAM_MAIL_FROM"
	envMailReplyTo               envName = "GARAM_MAIL_REPLY_TO"
	envMailConsoleURL            envName = "GARAM_MAIL_CONSOLE_URL"
	envMailEventTopics           envName = "GARAM_MAIL_EVENT_TOPICS"
	// The mail service that is told of organizations' domains
	// (ADR-0476 decision 3).
	envEmailDomainsRegion        envName = "GARAM_EMAIL_DOMAINS_REGION"
	envEmailDomainsAccessKeyFile envName = "GARAM_EMAIL_DOMAINS_ACCESS_KEY_FILE"
	envEmailDomainsSecretKeyFile envName = "GARAM_EMAIL_DOMAINS_SECRET_KEY_FILE"
	envEmailDomainsMaxPending    envName = "GARAM_EMAIL_DOMAINS_MAX_PENDING"
	envEmailInQueueURL           envName = "GARAM_EMAIL_IN_QUEUE_URL"
	envEmailInRegion             envName = "GARAM_EMAIL_IN_REGION"
	envEmailInTopic              envName = "GARAM_EMAIL_IN_TOPIC"
	envEmailInS3Endpoint         envName = "GARAM_EMAIL_IN_S3_ENDPOINT"
	envEmailInBucket             envName = "GARAM_EMAIL_IN_BUCKET"
	envEmailInPrefix             envName = "GARAM_EMAIL_IN_PREFIX"
	envEmailInAccessKeyFile      envName = "GARAM_EMAIL_IN_ACCESS_KEY_FILE"
	envEmailInSecretKeyFile      envName = "GARAM_EMAIL_IN_SECRET_KEY_FILE"
	envEmailInAddressHourly      envName = "GARAM_EMAIL_IN_ADDRESS_HOURLY"
	envEmailInOrgHourly          envName = "GARAM_EMAIL_IN_ORG_HOURLY"
	envEmailStoragePercent       envName = "GARAM_EMAIL_STORAGE_PERCENT"
	envEmailOutSMTPHost          envName = "GARAM_EMAIL_OUT_SMTP_HOST"
	envEmailOutSMTPPort          envName = "GARAM_EMAIL_OUT_SMTP_PORT"
	envEmailOutSMTPUsername      envName = "GARAM_EMAIL_OUT_SMTP_USERNAME"
	envEmailOutSMTPPasswordFile  envName = "GARAM_EMAIL_OUT_SMTP_PASSWORD_FILE"
	envEmailOutHeaders           envName = "GARAM_EMAIL_OUT_HEADERS"
	envEmailOutTagHeader         envName = "GARAM_EMAIL_OUT_TAG_HEADER"
	envEmailOutEventTopics       envName = "GARAM_EMAIL_OUT_EVENT_TOPICS"
	envEmailStopReturns          envName = "GARAM_EMAIL_STOP_RETURNS"
	envEmailStopReports          envName = "GARAM_EMAIL_STOP_REPORTS"
	envEmailOutDivisionHeader    envName = "GARAM_EMAIL_OUT_DIVISION_HEADER"
	envEmailSendBotDaily         envName = "GARAM_EMAIL_SEND_BOT_DAILY"
	envEmailSendOrgDaily         envName = "GARAM_EMAIL_SEND_ORG_DAILY"
	envEmailSendDaily            envName = "GARAM_EMAIL_SEND_DAILY"
	envEmailSignUp               envName = "GARAM_EMAIL_SIGN_UP"
	envAccountDeletion           envName = "GARAM_ACCOUNT_DELETION"
	envOrgExports                envName = "GARAM_ORG_EXPORTS"
	// envRemoteDevices serves the routes of a person's devices
	// (ADR-0447), to everyone or to the accounts it names.
	envRemoteDevices envName = "GARAM_REMOTE_DEVICES"
	// envStaffReaders names the accounts that are garam's staff (ADR-0479
	// decision 9).
	envStaffReaders envName = "GARAM_STAFF_READERS"
	// envPhotoUploads takes a person's new photo (ADR-0457).
	envPhotoUploads            envName = "GARAM_PHOTO_UPLOADS"
	envDefaultBotEngine        envName = "GARAM_DEFAULT_BOT_ENGINE"
	envLiveRelayAddr           envName = "GARAM_LIVE_RELAY_ADDR"
	envLiveRelayPeer           envName = "GARAM_LIVE_RELAY_PEER"
	envPodIP                   envName = "GARAM_POD_IP"
	envPreviewHost             envName = "GARAM_PREVIEW_HOST"
	envSPIFFETrustDomain       envName = "GARAM_SPIFFE_TRUST_DOMAIN"
	envSPIFFEBundleFile        envName = "GARAM_SPIFFE_BUNDLE_FILE"
	envSPIFFECertFile          envName = "GARAM_SPIFFE_CERT_FILE"
	envSPIFFEKeyFile           envName = "GARAM_SPIFFE_KEY_FILE"
	envMachineAddr             envName = "GARAM_MACHINE_ADDR"
	envMachineHealthAddr       envName = "GARAM_MACHINE_HEALTH_ADDR"
	envMetricsAddr             envName = "GARAM_METRICS_ADDR"
	envMachineTLSCertFile      envName = "GARAM_MACHINE_TLS_CERT_FILE"
	envMachineTLSKeyFile       envName = "GARAM_MACHINE_TLS_KEY_FILE"
	envMachineServerRootFile   envName = "GARAM_MACHINE_SERVER_ROOT_FILE"
	envMachineTrustedProxies   envName = "GARAM_MACHINE_TRUSTED_PROXIES"
	envMachineIssuer           envName = "GARAM_MACHINE_ISSUER"
	envMachineTokenURL         envName = "GARAM_MACHINE_TOKEN_URL"
	envTransitAddr             envName = "GARAM_TRANSIT_ADDR"
	envTransitNamespace        envName = "GARAM_TRANSIT_NAMESPACE"
	envTransitCAFile           envName = "GARAM_TRANSIT_CA_FILE"
	envTransitTokenFile        envName = "GARAM_TRANSIT_TOKEN_FILE"
	envTransitSigningKey       envName = "GARAM_TRANSIT_SIGNING_KEY"
	envTransitCoworkKey        envName = "GARAM_TRANSIT_COWORK_KEY"
	envTransitMount            envName = "GARAM_TRANSIT_MOUNT"
	envTransitIdentityFile     envName = "GARAM_TRANSIT_IDENTITY_FILE"
	envTransitAuthMount        envName = "GARAM_TRANSIT_AUTH_MOUNT"
	envTransitAuthRole         envName = "GARAM_TRANSIT_AUTH_ROLE"
	envAdapterBot              envName = "GARAM_ADAPTER_AGENT"
	envAdapterMachineURL       envName = "GARAM_ADAPTER_MACHINE_URL"
	envAdapterGatewayURL       envName = "GARAM_ADAPTER_GATEWAY_URL"
	envAdapterTokenFile        envName = "GARAM_ADAPTER_TOKEN_FILE"
	envAdapterControlToken     envName = "GARAM_ADAPTER_CONTROL_TOKEN_FILE"
	envAdapterServerRootFile   envName = "GARAM_ADAPTER_SERVER_ROOT_FILE"
	envAdapterControlURL       envName = "GARAM_ADAPTER_CONTROL_URL"
	envAdapterControlRoot      envName = "GARAM_ADAPTER_CONTROL_ROOT_FILE"
	envAdapterPlacementToken   envName = "GARAM_ADAPTER_PLACEMENT_TOKEN_FILE"
	envAdapterOutboxDir        envName = "GARAM_ADAPTER_OUTBOX_DIR"
	envAdapterSignMessages     envName = "GARAM_ADAPTER_SIGN_MESSAGES"
	envPolicyAddr              envName = "GARAM_POLICY_ADDR"
	envPolicyCAFile            envName = "GARAM_POLICY_CA_FILE"
	envPolicySigningKeyFile    envName = "GARAM_POLICY_SIGNING_KEY_FILE"
	envPolicyTokenIssuer       envName = "GARAM_POLICY_TOKEN_ISSUER"
	envIdentityIssuer          envName = "GARAM_IDENTITY_ISSUER"
	envIdentityServiceKeysFile envName = "GARAM_IDENTITY_SERVICE_KEYS_FILE"
	envIdentitySecondKeyFile   envName = "GARAM_IDENTITY_SECOND_KEY_FILE"
	envIdentitySecondKeyUntil  envName = "GARAM_IDENTITY_SECOND_KEY_UNTIL"
	envIdentityClients         envName = "GARAM_IDENTITY_CLIENTS"
	envAppDeployments          envName = "GARAM_APP_DEPLOYMENTS"
	envIdentityServiceJWKSURLs envName = "GARAM_IDENTITY_SERVICE_JWKS_URLS"
)

// envOr reads a declared name, or the fallback when it is unset or
// empty. It holds the module's only os.Getenv call, which is what
// makes the block above the whole of what the source reads.
func envOr(key envName, fallback string) string {
	if v := os.Getenv(string(key)); v != "" {
		return v
	}
	return fallback
}

// requestReadTimeout bounds how long a request has to arrive, not how
// long a handler may run, so a watch stream and a message wait are
// untouched and what it disconnects is a client that has stopped
// sending. Under HTTP/1.1 it is the connection's read deadline; under
// HTTP/2 a per-stream timer of the same length replaces that deadline
// once the headers are read, so a body is bounded on both (go1.26.7
// net/http). How long a body may take is not how much of it there may
// be, which is maxRequestBody's.
const requestReadTimeout = 30 * time.Second

// maxRequestBody bounds a request body before a decoder allocates for
// it. Both listeners read a body whole, so a schema's own maxLength
// bounds nothing until the string is already in memory, and thirty
// seconds of a fast link carries more than either process has. The
// largest body a specification admits is a message submission's 65536
// characters (ADR-0034), which weighs 768 KiB where a caller spends
// twelve bytes on each as an escaped surrogate pair; this is the next
// power of two above that. Some bodies are bounded otherwise: an
// instance's report at REP-6's 4 MiB (boundedBodies), and a file of the
// Cowork or of an order at its own 8 MiB and a part of a Cowork file at
// its own size (boundedAPIBodies).
const maxRequestBody = 1 << 20

// instanceRegistrationLimit reads how many instance registrations one
// client address may send a minute (REG-8); unset is zero, which the
// app service takes as its default. A positive integer is required, so
// a deployment cannot turn the bound off.
func instanceRegistrationLimit() (int, error) {
	raw := envOr(envInstanceRegistrationLimit, "")
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 {
		return 0, errorx.New(errorx.KindInvalidArgument,
			string(envInstanceRegistrationLimit)+" is a positive whole number of registrations per minute")
	}
	return limit, nil
}

// givenLimits reads how much given work begins in an hour, over an
// organization's bots, over one bot, and between one who asks and one
// bot, and how much in a minute from one Slack workspace; one unset is
// zero, which is the default.
func givenLimits() (botrun.Limits, error) {
	var l botrun.Limits
	for _, v := range []struct {
		env envName
		to  *int
		per string
	}{{envGivenOrgLimit, &l.Org, "an hour"}, {envGivenBotLimit, &l.Bot, "an hour"}, {envGivenAskerLimit, &l.Asker, "an hour"},
		{envSlackCallLimit, &l.Slack, "a minute"}} {
		raw := envOr(v.env, "")
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return botrun.Limits{}, errorx.New(errorx.KindInvalidArgument,
				string(v.env)+" is a positive whole number of starts "+v.per)
		}
		*v.to = n
	}
	return l, nil
}

// connectionCallLimit reads how many calls a minute one bot makes of
// one app connection; unset is zero, which the connection service takes
// as its default. A positive integer is required, so a deployment
// cannot turn the bound off.
func connectionCallLimit() (int, error) {
	raw := envOr(envConnectionCallLimit, "")
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 {
		return 0, errorx.New(errorx.KindInvalidArgument,
			string(envConnectionCallLimit)+" is a positive whole number of calls per minute")
	}
	return limit, nil
}

// botAccessTokenLifetime reads how long a bot access token is accepted; unset
// is zero, which bot.NewRecordService takes as its default.
func botAccessTokenLifetime() (time.Duration, error) {
	raw := envOr(envBotAccessTokenLifetime, "")
	if raw == "" {
		return 0, nil
	}
	lifetime, err := time.ParseDuration(raw)
	if err != nil {
		return 0, errorx.Wrap(err, string(envBotAccessTokenLifetime), errorx.KindInvalidArgument)
	}
	return lifetime, nil
}
