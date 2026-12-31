package identity

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// assertionWindow is how long a bot assertion lives, and how far its
// `iat` may be from garam's clock (ADR-0372 decision 2).
const assertionWindow = 60 * time.Second

// AssertionType is the `typ` of a bot assertion's header, which keeps
// another ES256 JWT from passing as one (ADR-0372 decision 2).
const AssertionType = "bot-assertion+jwt"

// maxScope is the most action names one exchange asks for.
const maxScope = 32

// assertionJTIPrefix keeps an assertion's `jti` from meeting a DPoP
// proof's in the store both are spent in.
const assertionJTIPrefix = "bot-assertion:"

// botAssertion is what a verified bot assertion names.
type botAssertion struct {
	// Bot is the assertion's `sub`.
	Bot grn.GRN
	// Bound is the RFC 7638 thumbprint of `cnf.jwk`, the key the
	// delegated token is bound to.
	Bound string
	// Key is the thumbprint of the key that signed it.
	Key string
	// JTI is the assertion's identifier, not yet spent.
	JTI string
	// BotRun is the run it is for, empty where it names none.
	BotRun string
}

// assertionClaims is an assertion's body.
type assertionClaims struct {
	Subject  string   `json:"sub"`
	Audience string   `json:"aud"`
	IssuedAt *float64 `json:"iat"`
	Expires  *float64 `json:"exp"`
	JTI      string   `json:"jti"`
	BotRun   *string  `json:"bot_run"`
	Cnf      struct {
		JWK json.RawMessage `json:"jwk"`
	} `json:"cnf"`
}

// verifyAssertion reads token as a bot assertion for the token
// endpoint at audience: an ES256 compact JWS whose header carries the
// signing key as `jwk`, issued at most a minute before now and lasting
// at most a minute, naming a bot and a public P-256 key to bind. It
// does not decide whose key it is, which is the session's, nor spend
// its `jti`. Every defect is [ErrInvalidGrant].
func verifyAssertion(token, audience string, now time.Time) (botAssertion, error) {
	signed, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(signed.Signatures) != 1 || len(token) > dpop.MaxProofLength {
		return botAssertion{}, ErrInvalidGrant
	}
	protected := signed.Signatures[0].Protected
	if typ, _ := protected.ExtraHeaders[jose.HeaderType].(string); typ != AssertionType {
		return botAssertion{}, ErrInvalidGrant
	}
	header := protected.JSONWebKey
	if header == nil {
		return botAssertion{}, ErrInvalidGrant
	}
	signing, ok := header.Key.(*ecdsa.PublicKey)
	if !ok || signing.Curve != elliptic.P256() {
		return botAssertion{}, ErrInvalidGrant
	}
	payload, err := signed.Verify(signing)
	if err != nil {
		return botAssertion{}, ErrInvalidGrant
	}
	var c assertionClaims
	if err := json.Unmarshal(payload, &c); err != nil || c.JTI == "" || c.Audience != audience ||
		c.IssuedAt == nil || c.Expires == nil {
		return botAssertion{}, ErrInvalidGrant
	}
	issued, expires := time.Unix(int64(*c.IssuedAt), 0), time.Unix(int64(*c.Expires), 0)
	if issued.Before(now.Add(-assertionWindow)) || issued.After(now.Add(assertionWindow)) ||
		!expires.After(now) || expires.Sub(issued) > assertionWindow {
		return botAssertion{}, ErrInvalidGrant
	}
	bot, err := grn.Parse(c.Subject)
	if err != nil {
		return botAssertion{}, ErrInvalidGrant
	}
	run := ""
	if c.BotRun != nil {
		if run = *c.BotRun; run == "" {
			return botAssertion{}, ErrInvalidGrant
		}
	}
	var bound jose.JSONWebKey
	if err := bound.UnmarshalJSON(c.Cnf.JWK); err != nil || !bound.IsPublic() {
		return botAssertion{}, ErrInvalidGrant
	}
	boundKey, ok := bound.Key.(*ecdsa.PublicKey)
	if !ok || boundKey.Curve != elliptic.P256() {
		return botAssertion{}, ErrInvalidGrant
	}
	boundJKT, err := dpop.Thumbprint(boundKey)
	if err != nil {
		return botAssertion{}, ErrInvalidGrant
	}
	signerJKT, err := dpop.Thumbprint(signing)
	if err != nil {
		return botAssertion{}, ErrInvalidGrant
	}
	return botAssertion{Bot: bot, Bound: boundJKT, Key: signerJKT, JTI: c.JTI, BotRun: run}, nil
}

// errNoProofs is an issuer built without [WithDPoP] asked for a
// desktop's exchange.
var errNoProofs = errorx.New(errorx.KindInternal,
	"identity: the issuer holds no store to spend an assertion's jti in")

// exchangeForBot answers a desktop's exchange for a bot's token
// (ADR-0372): session, the subject token's, is bound to a key, the
// assertion is signed by that key, its `jti` is spent now and the bot
// it names is the session's person's, which [Issuer.IssueDelegation]
// reads from the bot's record. Where one fails the answer is
// [ErrInvalidGrant] and says no more, so a caller learns nothing of
// which bots exist.
func (i *Issuer) exchangeForBot(ctx context.Context, req ExchangeRequest, session *authn.Session,
	now time.Time) (Exchanged, error) {
	if i.proofs == nil {
		return Exchanged{}, errNoProofs
	}
	scope := strings.Fields(req.Scope)
	if !askedActions(req.Audience, scope) || req.Errand != "" && !errandScope(scope) {
		return Exchanged{}, ErrInvalidRequest
	}
	if session.Key == "" {
		return Exchanged{}, ErrInvalidGrant
	}
	asserted, err := verifyAssertion(req.ActorToken, i.issuer+TokenPath, now)
	if err != nil {
		return Exchanged{}, err
	}
	if asserted.Key != session.Key || !isGRNOf(asserted.Bot, "bot") ||
		(asserted.Bot.Organization == grn.RootOwner) != (req.Errand != "") {
		return Exchanged{}, ErrInvalidGrant
	}
	if req.Errand != "" && asserted.BotRun != "" {
		return Exchanged{}, ErrInvalidRequest
	}
	lifetime := min(signer.MaxDelegationLifetime, session.ExpiresAt.Sub(now)).Truncate(time.Second)
	if lifetime < time.Second {
		return Exchanged{}, ErrInvalidGrant
	}
	if err := i.proofs.SpendJTI(ctx, asserted.Key, assertionJTIPrefix+asserted.JTI); err != nil {
		if errors.Is(err, dpop.ErrProofInvalid) {
			return Exchanged{}, ErrInvalidGrant
		}
		return Exchanged{}, err
	}
	run := 0
	if req.Errand != "" {
		if run, err = i.runAtWork(ctx, document.ErrandWord{
			Owner: session.User.String(), Bot: asserted.Bot.String(), ID: req.Errand, Session: session.ID, Key: asserted.Bound,
		}); err != nil {
			return Exchanged{}, err
		}
	}
	issued, err := i.IssueDelegation(ctx, Delegation{
		Owner: session.User, Bot: asserted.Bot, Audience: req.Audience, Scope: scope,
		ClientID: session.Name, SessionID: session.ID, KeyThumbprint: asserted.Bound, Lifetime: lifetime,
		Errand: req.Errand, Run: run, BotRun: asserted.BotRun,
	})
	return issued, refuseNotDelegable(err)
}

// refuseNotDelegable is err, with [ErrNotDelegable] and
// [ErrBotSwitchedOff] answered as [ErrInvalidGrant], so a desktop
// learns nothing of which bots exist or which are off.
func refuseNotDelegable(err error) error {
	if errors.Is(err, ErrNotDelegable) || errors.Is(err, ErrBotSwitchedOff) {
		return ErrInvalidGrant
	}
	return err
}

// BotMayAsk reports whether a bot's token may carry action in its
// scope, which every exchange that takes a bot's scope reads
// ([app.BotMayAsk]).
func BotMayAsk(action string) bool {
	return app.BotMayAsk(action)
}

// askedActions reports whether scope is one to maxScope distinct names
// of actions in the catalogue of the service audience stands for: the
// policy audience for any service's, codehub for its own. It decides
// what may be asked and not what is allowed, which the policy service
// decides at use for the owner and the bot both (ADR-0372 decision 3).
func askedActions(audience string, scope []string) bool {
	if len(scope) == 0 || len(scope) > maxScope {
		return false
	}
	prefix := ""
	if audience == AudienceCodehub {
		prefix = AudienceCodehub + ":"
	}
	known := map[string]bool{}
	for _, action := range grn.Actions() {
		if !BotMayAsk(action.Name) {
			continue
		}
		if strings.HasPrefix(action.Name, prefix) {
			known[action.Name] = true
		}
	}
	seen := map[string]bool{}
	for _, name := range scope {
		if !known[name] || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}
