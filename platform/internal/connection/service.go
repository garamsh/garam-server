package connection

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Config is what a Service is made with.
type Config struct {
	// Providers are the apps the deployment offers and where they send
	// the browser back.
	Providers Providers
	// Switches says whether a bot is switched off (ADR-0368), which a
	// cluster is handed no token for; nil refuses every cluster's
	// issuance as unavailable.
	Switches Switches
	// Sealer seals every token under the platform's connection key; nil
	// answers every change ErrNotConfigured.
	Sealer Sealer
	// HTTPClient calls the providers; nil is one with no other setting.
	HTTPClient *http.Client
	// Caller reaches the services garam calls itself; nil answers their
	// tools and calls ErrNotConfigured.
	Caller Caller
	// Slack reaches Slack for garam's own app, and is nil as Caller is.
	Slack Poster
	// CallsPerMinute bounds one bot's calls of one connection; zero is
	// DefaultCallsPerMinute.
	CallsPerMinute int
	// Logger records a provider's refusal or failure, never a token;
	// nil logs nothing.
	Logger *slog.Logger
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Switches reads bots' switches.
type Switches interface {
	// SwitchedOff reports whether bot is switched off.
	SwitchedOff(ctx context.Context, organization, bot grn.GRN) (bool, error)
}

// Service keeps an organization's app connections.
type Service struct {
	store     Store
	sealer    Sealer
	providers map[string]Provider
	ordered   []Provider
	redirect  string
	oauth     oauth
	logger    *slog.Logger
	now       func() time.Time
	// issueLimit counts each record's issuances.
	issueLimit *operator.Limiter
	switches   Switches
	caller     Caller
	slack      Poster
	// callLimit counts each bot's calls of each connection.
	callLimit *operator.Limiter
}

// NewService makes a Service over store.
func NewService(store Store, cfg Config) *Service {
	s := &Service{store: store, sealer: cfg.Sealer, providers: map[string]Provider{},
		switches: cfg.Switches, caller: cfg.Caller, slack: cfg.Slack, redirect: cfg.Providers.RedirectURL, oauth: oauth{hc: cfg.HTTPClient}, logger: cfg.Logger, now: cfg.Now}
	if s.oauth.hc == nil {
		s.oauth.hc = &http.Client{}
	}
	if s.logger == nil {
		s.logger = slog.New(slog.DiscardHandler)
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.issueLimit = operator.NewLimiter(operator.LimiterConfig{Limit: IssuesPerCluster,
		Window: operator.ExchangeWindow, MaxKeys: operator.TrackedClients, Now: s.now})
	if cfg.CallsPerMinute == 0 {
		cfg.CallsPerMinute = DefaultCallsPerMinute
	}
	s.callLimit = operator.NewLimiter(operator.LimiterConfig{Limit: cfg.CallsPerMinute,
		Window: time.Minute, MaxKeys: operator.TrackedClients, Now: s.now})
	for _, p := range cfg.Providers.List {
		s.providers[p.ID] = p
		s.ordered = append(s.ordered, p)
	}
	slices.SortFunc(s.ordered, func(a, b Provider) int { return strings.Compare(a.ID, b.ID) })
	return s
}

// Token is an access token as a gateway is handed it: the token, when
// it lapses (zero where the provider named no expiry), and where and
// how it is sent.
type Token struct {
	AccessToken string
	ExpiresAt   time.Time
	Hosts       []string
	Header      Header
}

// Providers answers the apps the deployment offers, by id.
func (s *Service) Providers() []Provider { return s.ordered }

// Provider answers the provider named id, and the zero Provider for one
// the deployment names no longer.
func (s *Service) Provider(id string) Provider { return s.providers[id] }

// SlackApp answers garam's own Slack app, and where Slack sends a member
// back to who links their account, or false where the deployment has none.
func (s *Service) SlackApp() (app Provider, linkURL string, ok bool) {
	for _, p := range s.ordered {
		if p.SlackApp != nil {
			return p, Providers{RedirectURL: s.redirect}.SlackLinkURL(), true
		}
	}
	return Provider{}, "", false
}

// OfSlackApp reports whether the provider is garam's own Slack app.
func (s *Service) OfSlackApp(provider string) bool { return s.providers[provider].SlackApp != nil }

func (s *Service) configured() error {
	if s.sealer == nil {
		return ErrNotConfigured
	}
	return nil
}

// Start begins connecting the app p under name for user, and answers
// the provider's authorization URL. A name the organization holds is
// connected again, with its own provider only.
func (s *Service) Start(ctx context.Context, org, user grn.GRN, name, providerID string, scopes []string) (string, error) {
	if err := s.configured(); err != nil {
		return "", err
	}
	if err := CheckName(name); err != nil {
		return "", err
	}
	p, ok := s.providers[providerID]
	if !ok {
		return "", ErrProvider
	}
	if !validScopes(scopes) || p.SlackApp != nil && len(scopes) > 0 {
		return "", ErrScopes
	}
	if len(scopes) == 0 {
		scopes = p.Scopes
	}
	held, _, err := s.store.Get(ctx, org, name)
	switch {
	case err == nil && held.Provider != p.ID:
		return "", ErrProviderMismatch
	case err != nil && !errors.Is(err, ErrNotFound):
		return "", err
	}
	if p.SlackApp != nil {
		if err := s.alone(ctx, org, name, p); err != nil {
			return "", err
		}
	}
	c := client{id: p.ClientID, secret: p.ClientSecret}
	registered := p.ClientID == ""
	if registered {
		if c, err = s.oauth.register(ctx, p, s.redirect); err != nil {
			s.logger.WarnContext(ctx, "app connection client registration failed",
				slog.String("org", org.String()), slog.String("connection", name), slog.String("provider", p.ID))
			return "", err
		}
	}
	state, verifier := randomToken(), randomToken()
	hash := stateHash(state)
	f := Flow{Org: org, Name: name, Provider: p.ID, Scopes: scopes, User: user, ExpiresAt: s.now().Add(FlowTTL)}
	if f.Verifier, err = s.sealer.Seal(ctx, flowBinding(hash, sealedVerifier), []byte(verifier)); err != nil {
		return "", errorx.Wrap(err, "seal a connecting flow", errorx.KindInternal)
	}
	if registered {
		f.ClientID = c.id
		if c.secret != "" {
			if f.ClientSecret, err = s.sealer.Seal(ctx, flowBinding(hash, sealedSecret), []byte(c.secret)); err != nil {
				return "", errorx.Wrap(err, "seal a connecting flow", errorx.KindInternal)
			}
		}
	}
	if err := s.store.PutFlow(ctx, hash, f); err != nil {
		return "", err
	}
	return authorizationURL(p, c, s.redirect, state, verifier, scopes)
}

// alone refuses name where the organization has p by another name.
func (s *Service) alone(ctx context.Context, org grn.GRN, name string, p Provider) error {
	held, err := s.store.List(ctx, org)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(held, func(c Record) bool { return c.Provider == p.ID && c.Name != name }) {
		return ErrSlackConnected
	}
	return nil
}

// Take spends the live flow state names that user started, answering
// it so its organization can be authorized before Finish.
func (s *Service) Take(ctx context.Context, user grn.GRN, state string) (Flow, error) {
	if err := s.configured(); err != nil {
		return Flow{}, err
	}
	return s.store.TakeFlow(ctx, stateHash(state), user)
}

// Exchanged is what a provider answered for a flow, which Keep keeps.
type Exchanged struct {
	flow     Flow
	provider Provider
	client   client
	tokens   tokens
}

// Exchange exchanges the provider's code for f's tokens. A code is good
// for one exchange. iss is what the redirect carried, empty for none.
func (s *Service) Exchange(ctx context.Context, f Flow, state, code, iss string) (Exchanged, error) {
	p, ok := s.providers[f.Provider]
	if !ok {
		return Exchanged{}, ErrProvider
	}
	if !issuedBy(p, iss) {
		return Exchanged{}, ErrProviderRefused
	}
	hash := stateHash(state)
	verifier, err := s.sealer.Open(ctx, flowBinding(hash, sealedVerifier), f.Verifier)
	if err != nil {
		return Exchanged{}, errorx.Wrap(err, "open a connecting flow", errorx.KindInternal)
	}
	c := client{id: p.ClientID, secret: p.ClientSecret}
	if f.ClientID != "" {
		c = client{id: f.ClientID}
		if f.ClientSecret != nil {
			secret, err := s.sealer.Open(ctx, flowBinding(hash, sealedSecret), f.ClientSecret)
			if err != nil {
				return Exchanged{}, errorx.Wrap(err, "open a connecting flow", errorx.KindInternal)
			}
			c.secret = string(secret)
		}
	}
	t, err := s.oauth.exchange(ctx, p, c, s.redirect, code, string(verifier))
	if err != nil {
		s.logger.WarnContext(ctx, "app connection code exchange failed", slog.String("org", f.Org.String()),
			slog.String("connection", f.Name), slog.String("provider", p.ID), slog.String("reason", reasonOf(err)))
		return Exchanged{}, err
	}
	return Exchanged{flow: f, provider: p, client: c, tokens: t}, nil
}

// Keep seals the tokens of an exchange and keeps the connection as
// connected by its flow's user. told are written with it where it
// reaches more than the one it replaces did.
func (s *Service) Keep(ctx context.Context, e Exchanged, told ...Told) (Record, error) {
	f, p, c, t := e.flow, e.provider, e.client, e.tokens
	r := s.made(e)
	sealed := Sealed{ClientID: f.ClientID}
	var err error
	if err := s.sealTokens(ctx, f.Org, f.Name, t, &sealed); err != nil {
		return Record{}, err
	}
	if c.secret != "" && f.ClientID != "" {
		if sealed.ClientSecret, err = s.sealer.Seal(ctx, binding(f.Org, f.Name, sealedSecret), []byte(c.secret)); err != nil {
			return Record{}, errorx.Wrap(err, "seal a connection", errorx.KindInternal)
		}
	}
	if _, err := s.store.Connect(ctx, r, sealed, told...); err != nil {
		if closing(err) {
			s.giveBack(ctx, p, c, r, t)
		}
		return Record{}, err
	}
	return r, nil
}

// Stands asks Slack whether the token of kept is good still, and ends kept
// where it is not. The app may have been removed, or the token revoked with
// another connection's, between the exchange and the keeping of it, and the
// event that says so came before there was a connection to end. It asks no
// other provider. Where Slack does not answer, kept stands.
func (s *Service) Stands(ctx context.Context, e Exchanged, kept Record) error {
	if e.provider.SlackApp == nil {
		return nil
	}
	ended, err := s.oauth.slackTokenEnded(ctx, e.provider, e.tokens.AccessToken)
	if err != nil {
		s.logger.WarnContext(ctx, "a new Slack connection was not asked about", slog.String("org", kept.Org.String()),
			slog.String("connection", kept.Name), slog.String("error", err.Error()))
		return nil
	}
	if !ended {
		return nil
	}
	if err := s.store.EndInstallation(orgchange.ByGaram(context.WithoutCancel(ctx)), kept); err != nil {
		return err
	}
	return ErrProviderRefused
}

// made is the record e's tokens are kept as.
func (s *Service) made(e Exchanged) Record {
	f, p, t := e.flow, e.provider, e.tokens
	scopes := f.Scopes
	if t.Scope != "" {
		scopes = strings.Fields(t.Scope)
	}
	return Record{Org: f.Org, Name: f.Name, Provider: p.ID, Scopes: scopes, ConnectedBy: f.User.String(),
		ConnectedAt: s.now(), Status: StatusConnected, Account: t.account, Called: p.Called(), Workspace: t.workspace}
}

// ReachedBots are the bots that have the connection e is to replace,
// where what e holds reaches more: those whose configurers are told. It
// is none for a connection that is new or reaches no further.
func (s *Service) ReachedBots(ctx context.Context, e Exchanged) ([]grn.GRN, error) {
	org, name := e.flow.Org, e.flow.Name
	held, _, err := s.store.Get(ctx, org, name)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return nil, nil
	}
	if err != nil || !ReachesMore(held, s.made(e)) {
		return nil, err
	}
	given, err := s.store.GivenBots(ctx, org)
	if err != nil {
		return nil, err
	}
	var bots []grn.GRN
	for _, g := range given[name] {
		if Allows(held, g.Bot) {
			bots = append(bots, g.Bot)
		}
	}
	return bots, nil
}

// giveBack asks p to revoke the tokens of a connection refused because
// its organization, or the account that made it, is being deleted: nobody
// keeps them. Any other refusal
// revokes nothing, for a provider may end with one token the connection
// the organization already has.
func (s *Service) giveBack(ctx context.Context, p Provider, c client, r Record, t tokens) {
	if p.Revocation == "" {
		return
	}
	token, hint := t.RefreshToken, refreshHint
	if token == "" {
		token, hint = t.AccessToken, accessHint
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revocationWithin)
	defer cancel()
	if err := s.ending(ctx, p, r, func(ctx context.Context) error { return s.oauth.revoke(ctx, p, c, token, hint) }); err != nil {
		s.revocationFailed(ctx, p, r, err)
	}
}

// ending runs revoke for r, which nothing keeps. A workspace has one
// installation of garam's Slack app, so a token of it is revoked only
// where no connection is of that workspace (ADR-0478 decision 1).
func (s *Service) ending(ctx context.Context, p Provider, r Record, revoke func(ctx context.Context) error) error {
	switch {
	case p.SlackApp == nil:
		return revoke(ctx)
	case r.Workspace == nil:
		return nil
	}
	return s.store.WhileUnbound(ctx, r.Workspace.ID, revoke)
}

// closing is whether a connection was refused since its organization, or
// the account that made it, is being deleted.
func closing(err error) bool {
	return errors.Is(err, pgxerr.ErrOrgDeleting) || errors.Is(err, user.ErrAccountClosing)
}

// Discard asks the provider to revoke the tokens of an exchange that was
// refused for why and that nobody keeps. Keep did it already for one
// that is closing. Where the organization has a connection with the
// provider, it asks nothing: the revocation may end that one too. A
// failure is logged.
func (s *Service) Discard(ctx context.Context, e Exchanged, why error) {
	if closing(why) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	r := Record{Org: e.flow.Org, Name: e.flow.Name, Provider: e.provider.ID, Workspace: e.tokens.workspace}
	if e.provider.SlackApp != nil {
		s.giveBack(ctx, e.provider, e.client, r, e.tokens)
		return
	}
	held, err := s.store.List(ctx, r.Org)
	if err != nil {
		s.revocationFailed(ctx, e.provider, r, err)
		return
	}
	if !slices.ContainsFunc(held, func(c Record) bool { return c.Provider == r.Provider }) {
		s.giveBack(ctx, e.provider, e.client, r, e.tokens)
	}
}

// List answers the organization's connections by name.
func (s *Service) List(ctx context.Context, org grn.GRN) ([]Record, error) {
	return s.store.List(ctx, org)
}

// Disconnect removes the connection, and then asks its provider to
// revoke the refresh token where it names a revocation endpoint: one
// whose removal is refused goes on working. A revocation that fails is
// logged.
func (s *Service) Disconnect(ctx context.Context, org grn.GRN, name string, actor grn.GRN) error {
	taken, err := s.store.Delete(ctx, org, name, actor)
	if err != nil {
		return err
	}
	// Nothing else knows the token any more, so whoever asked and left
	// does not end this.
	asking, cancel := context.WithTimeout(context.WithoutCancel(ctx), revocationWithin)
	defer cancel()
	s.askRevocation(asking, taken.Record, taken.Sealed)
	return nil
}

// Revocations nobody waits long for: how many are asked at once,
// and how long a provider has for one.
const (
	revocationsAtOnce = 8
	revocationWithin  = 2 * time.Second
)

// DisconnectAll disconnects every connection of the organization, as
// Disconnect does. Every provider is asked, and has revocationWithin for
// each connection.
func (s *Service) DisconnectAll(ctx context.Context, org, actor grn.GRN) error {
	held, err := s.store.List(ctx, org)
	if err != nil {
		return err
	}
	var all errgroup.Group
	all.SetLimit(revocationsAtOnce)
	for _, c := range held {
		all.Go(func() error {
			err := s.Disconnect(ctx, org, c.Name, actor)
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			return err
		})
	}
	return all.Wait()
}

// RevokeTaken asks the providers of connections already removed to revoke
// them, for as long as ctx lasts. A failure is logged.
func (s *Service) RevokeTaken(ctx context.Context, taken []Taken) {
	var all errgroup.Group
	all.SetLimit(revocationsAtOnce)
	for _, t := range taken {
		all.Go(func() error {
			asking, cancel := context.WithTimeout(ctx, revocationWithin)
			defer cancel()
			s.askRevocation(asking, t.Record, t.Sealed)
			return nil
		})
	}
	_ = all.Wait()
}

// askRevocation asks r's provider to revoke it, where it names a
// revocation endpoint. A failure is logged and holds nothing back.
func (s *Service) askRevocation(ctx context.Context, r Record, sealed Sealed) {
	p, ok := s.providers[r.Provider]
	if !ok || p.Revocation == "" || s.sealer == nil {
		return
	}
	if err := s.ending(ctx, p, r, func(ctx context.Context) error { return s.revoke(ctx, p, r, sealed) }); err != nil {
		s.revocationFailed(ctx, p, r, err)
	}
}

func (s *Service) revocationFailed(ctx context.Context, p Provider, r Record, err error) {
	s.logger.WarnContext(ctx, "app connection revocation failed", slog.String("org", r.Org.String()),
		slog.String("connection", r.Name), slog.String("provider", p.ID), slog.String("reason", reasonOf(err)))
}

// The token_type_hint values of RFC 7009 §2.1.
const refreshHint, accessHint = "refresh_token", "access_token"

func (s *Service) revoke(ctx context.Context, p Provider, r Record, sealed Sealed) error {
	what, hint := sealedRefresh, refreshHint
	value := sealed.RefreshToken
	if value == nil {
		what, hint, value = sealedAccess, accessHint, sealed.AccessToken
	}
	token, err := s.sealer.Open(ctx, binding(r.Org, r.Name, what), value)
	if err != nil {
		return errorx.Wrap(err, "open a connection", errorx.KindInternal)
	}
	c, err := s.clientOf(ctx, p, r, sealed)
	if err != nil {
		return err
	}
	return s.oauth.revoke(ctx, p, c, string(token), hint)
}

// SetAllowList replaces which of the organization's bots may use the
// connection.
func (s *Service) SetAllowList(ctx context.Context, org grn.GRN, name string, list AllowList, actor grn.GRN) (Record, error) {
	if list.All {
		list.Bots = nil
	}
	if len(list.Bots) > MaxAllowedBots {
		return Record{}, ErrAllowList
	}
	seen := map[string]bool{}
	bots := make([]grn.GRN, 0, len(list.Bots))
	for _, b := range list.Bots {
		if !isBotOf(b, org) {
			return Record{}, ErrAllowList
		}
		if !seen[b.String()] {
			seen[b.String()] = true
			bots = append(bots, b)
		}
	}
	slices.SortFunc(bots, func(a, b grn.GRN) int { return strings.Compare(a.String(), b.String()) })
	list.Bots = bots
	return s.store.SetAllowList(ctx, org, name, list, actor)
}

// AccessTokenFor answers the connection's access token for bot, once
// the issuing call has decided from the caller's credential that bot
// is the one asking: ErrNotFound where the organization holds no such
// connection, ErrNotAllowed where its allow list does not name bot,
// and as AccessToken otherwise. ErrNotAllowed too where bot was not
// given the connection.
func (s *Service) AccessTokenFor(ctx context.Context, org grn.GRN, name string, bot grn.GRN) (Token, error) {
	r, _, err := s.store.Get(ctx, org, name)
	if err != nil {
		return Token{}, err
	}
	// The token garam uses itself leaves it for that service alone,
	// whatever the allow list says.
	// The row says so too, for this process's file may be an older one.
	if p, ok := s.providers[r.Provider]; r.Called || ok && p.Called() {
		return Token{}, ErrNotAllowed
	}
	if !Allows(r, bot) {
		return Token{}, ErrNotAllowed
	}
	// The list says the bot may have it, and this row that it does.
	given, err := s.store.Given(ctx, org, name, bot)
	if err != nil {
		return Token{}, err
	}
	if !given {
		return Token{}, ErrNotAllowed
	}
	off, err := s.switchedOff(ctx, org, bot)
	if err != nil {
		return Token{}, err
	}
	if off {
		return Token{}, ErrNotAllowed
	}
	return s.tokenFor(ctx, r, "")
}

// switchedOff reports whether bot is switched off (ADR-0368), and is
// ErrNotConfigured where nothing reads the switches.
func (s *Service) switchedOff(ctx context.Context, org, bot grn.GRN) (bool, error) {
	if s.switches == nil {
		return false, ErrNotConfigured
	}
	return s.switches.SwitchedOff(ctx, org, bot)
}

// SameServiceAs are the providers that are the service of provider by
// another way.
func (s *Service) SameServiceAs(provider string) []string {
	return s.sameServiceAs(provider)
}

// Allows reports whether r's allow list lets bot use it.
func Allows(r Record, bot grn.GRN) bool {
	if !isBotOf(bot, r.Org) {
		return false
	}
	return r.AllowList.All || slices.ContainsFunc(r.AllowList.Bots, func(b grn.GRN) bool { return b == bot })
}

// AccessToken answers the connection's access token, renewing it under
// the connection's lock where it lapses within a minute. A provider
// that refuses the renewal marks the connection reconnect_needed and
// answers ErrReconnectNeeded; one that cannot be reached answers
// ErrProviderUnavailable and changes nothing.
func (s *Service) AccessToken(ctx context.Context, org grn.GRN, name string) (Token, error) {
	if err := s.configured(); err != nil {
		return Token{}, err
	}
	r, _, err := s.store.Get(ctx, org, name)
	if err != nil {
		return Token{}, err
	}
	return s.tokenFor(ctx, r, "")
}

// tokenFor answers the access token of the connecting decided, on which
// the caller chose where the token goes: ErrNotFound where the name is
// another provider's by now or was connected again. With refused, the
// token a service refused, it answers one newer than that, renewed
// where refused is still the one kept.
func (s *Service) tokenFor(ctx context.Context, decided Record, refused string) (Token, error) {
	if err := s.configured(); err != nil {
		return Token{}, err
	}
	r, sealed, err := s.store.Get(ctx, decided.Org, decided.Name)
	if err != nil {
		return Token{}, err
	}
	if !sameConnecting(decided, r) {
		return Token{}, ErrNotFound
	}
	if refused == "" && r.Status == StatusConnected && s.fresh(sealed) {
		return s.tokenOf(ctx, r, sealed)
	}
	r, sealed, err = s.store.Renew(ctx, r.Org, r.Name, func(r Record, sealed Sealed) (Renewal, error) {
		if !sameConnecting(decided, r) {
			return Renewal{}, ErrNotFound
		}
		return s.renew(ctx, r, sealed, refused)
	})
	if err != nil {
		return Token{}, err
	}
	if r.Status != StatusConnected {
		return Token{}, ErrReconnectNeeded
	}
	return s.tokenOf(ctx, r, sealed)
}

func sameConnecting(a, b Record) bool { return a.Provider == b.Provider && a.Number == b.Number }

// renew decides, under the connection's lock, what its renewal keeps.
// With refused, the token a service refused, it renews where that is
// still the one kept, however long it has to live.
func (s *Service) renew(ctx context.Context, r Record, sealed Sealed, refused string) (Renewal, error) {
	if r.Status != StatusConnected {
		return Renewal{}, nil
	}
	if refused == "" {
		if s.fresh(sealed) {
			return Renewal{}, nil
		}
	} else {
		kept, err := s.sealer.Open(ctx, binding(r.Org, r.Name, sealedAccess), sealed.AccessToken)
		if err != nil {
			return Renewal{}, errorx.Wrap(err, "open a connection", errorx.KindInternal)
		}
		if string(kept) != refused {
			return Renewal{}, nil
		}
	}
	p, ok := s.providers[r.Provider]
	if !ok || sealed.RefreshToken == nil {
		return Renewal{ReconnectNeeded: true}, nil
	}
	refreshToken, err := s.sealer.Open(ctx, binding(r.Org, r.Name, sealedRefresh), sealed.RefreshToken)
	if err != nil {
		return Renewal{}, errorx.Wrap(err, "open a connection", errorx.KindInternal)
	}
	c, err := s.clientOf(ctx, p, r, sealed)
	if err != nil {
		return Renewal{}, err
	}
	// The provider may have replaced the refresh token by the time a
	// caller leaves, so the renewal does not leave with it.
	t, err := s.oauth.refresh(context.WithoutCancel(ctx), p, c, string(refreshToken))
	switch {
	case errors.Is(err, ErrProviderRefused):
		s.logger.WarnContext(ctx, "app connection renewal refused; it needs connecting again",
			slog.String("org", r.Org.String()), slog.String("connection", r.Name), slog.String("provider", p.ID))
		return Renewal{ReconnectNeeded: true}, nil
	case err != nil:
		s.logger.WarnContext(ctx, "app connection renewal failed", slog.String("org", r.Org.String()),
			slog.String("connection", r.Name), slog.String("provider", p.ID), slog.String("reason", reasonOf(err)))
		return Renewal{}, err
	}
	renewed := Sealed{ClientID: sealed.ClientID, ClientSecret: sealed.ClientSecret, RefreshToken: sealed.RefreshToken}
	if err := s.sealTokens(context.WithoutCancel(ctx), r.Org, r.Name, t, &renewed); err != nil {
		return Renewal{}, err
	}
	return Renewal{Sealed: &renewed}, nil
}

// sealTokens seals t's access token, its expiry and, where it carries
// one, its refresh token into sealed.
func (s *Service) sealTokens(ctx context.Context, org grn.GRN, name string, t tokens, sealed *Sealed) error {
	var err error
	if sealed.AccessToken, err = s.sealer.Seal(ctx, binding(org, name, sealedAccess), []byte(t.AccessToken)); err != nil {
		return errorx.Wrap(err, "seal a connection", errorx.KindInternal)
	}
	sealed.AccessExpiresAt = time.Time{}
	if t.ExpiresIn > 0 {
		sealed.AccessExpiresAt = s.now().Add(time.Duration(t.ExpiresIn) * time.Second)
	}
	if t.RefreshToken != "" {
		if sealed.RefreshToken, err = s.sealer.Seal(ctx, binding(org, name, sealedRefresh), []byte(t.RefreshToken)); err != nil {
			return errorx.Wrap(err, "seal a connection", errorx.KindInternal)
		}
	}
	return nil
}

// clientOf is the client a connection renews and revokes as: the one
// registered for it, or the deployment's.
func (s *Service) clientOf(ctx context.Context, p Provider, r Record, sealed Sealed) (client, error) {
	if sealed.ClientID == "" {
		return client{id: p.ClientID, secret: p.ClientSecret}, nil
	}
	c := client{id: sealed.ClientID}
	if sealed.ClientSecret != nil {
		secret, err := s.sealer.Open(ctx, binding(r.Org, r.Name, sealedSecret), sealed.ClientSecret)
		if err != nil {
			return client{}, errorx.Wrap(err, "open a connection", errorx.KindInternal)
		}
		c.secret = string(secret)
	}
	return c, nil
}

// fresh reports whether sealed's access token outlives the renewal
// margin; one with no expiry always does.
func (s *Service) fresh(sealed Sealed) bool {
	return sealed.AccessExpiresAt.IsZero() || sealed.AccessExpiresAt.After(s.now().Add(renewBefore))
}

// tokenOf opens r's access token as a gateway is handed it.
func (s *Service) tokenOf(ctx context.Context, r Record, sealed Sealed) (Token, error) {
	p, ok := s.providers[r.Provider]
	if !ok {
		return Token{}, ErrReconnectNeeded
	}
	access, err := s.sealer.Open(ctx, binding(r.Org, r.Name, sealedAccess), sealed.AccessToken)
	if err != nil {
		return Token{}, errorx.Wrap(err, "open a connection", errorx.KindInternal)
	}
	return Token{AccessToken: string(access), ExpiresAt: sealed.AccessExpiresAt, Hosts: p.Hosts, Header: p.Header}, nil
}

// isBotOf reports whether b names a bot of the organization org is.
func isBotOf(b, org grn.GRN) bool {
	return b.Organization == org.Identifier && b.Service == "iam" && b.ServiceType == "bot" &&
		b.Ancestors == "" && b.Locator == "" && b.Identifier != ""
}

// validScopes reports whether scopes are at most 50 of 1 to 256
// printable characters with no space.
func validScopes(scopes []string) bool {
	if len(scopes) > maxScopes {
		return false
	}
	for _, scope := range scopes {
		if scope == "" || len(scope) > maxScopeLen {
			return false
		}
		for _, r := range scope {
			if unicode.IsSpace(r) || !unicode.IsPrint(r) {
				return false
			}
		}
	}
	return true
}

// randomToken is 256 random bits, base64url without padding.
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// stateHash is the SHA-256 of a flow's state, which is all that is kept
// of it.
func stateHash(state string) []byte {
	sum := sha256.Sum256([]byte(state))
	return sum[:]
}

// reasonOf is a provider failure's code, as a log line may carry it:
// never what the provider answered.
func reasonOf(err error) string {
	code, _, _ := errorx.CodeOf(err)
	return code
}

// NobodyAnswersTold says whether it was already told that nobody answers
// for the bot, so that a call made again asks nothing about who may
// configure it. Who may only later is not told.
func (s *Service) NobodyAnswersTold(ctx context.Context, org, bot grn.GRN) (bool, error) {
	return s.store.NobodyAnswersTold(ctx, org, bot)
}

// NobodyAnswers tells told that a call of their bot through the
// connection name would be asked and nobody answers for the bot.
func (s *Service) NobodyAnswers(ctx context.Context, org grn.GRN, name string, told []Told) error {
	return s.store.NobodyAnswers(ctx, org, name, told)
}
