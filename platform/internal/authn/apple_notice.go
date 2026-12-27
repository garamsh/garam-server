package authn

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrAppleNoticeRejected refuses what is not a notice of Apple's to garam.
var ErrAppleNoticeRejected = errorx.New(errorx.KindUnauthenticated, "the notice was not accepted")

// AppleNotice is what Apple tells of a person's Apple Account.
type AppleNotice struct {
	// Event is Apple's word for what happened.
	Event string
	// Of is the way to sign in it is of.
	Of SignIn
	// At is when it happened.
	At time.Time
}

// EndsSignIns reports whether the person took their consent back, by
// ending it or by deleting their Apple Account.
func (n AppleNotice) EndsSignIns() bool {
	return n.Event == "consent-revoked" || n.Event == "account-deleted"
}

// AppleNotices reads the notices Apple sends garam's server (garam
// ADR-0462 decision 21).
type AppleNotices struct {
	audiences []string
	verifier  *oidc.IDTokenVerifier
	now       func() time.Time
}

// NewAppleNotices takes the notices whose audience is one of audiences,
// which are what garam signs in with at Apple. issuer defaults to Apple's
// own and exists for tests.
func NewAppleNotices(ctx context.Context, audiences []string, issuer string) (*AppleNotices, error) {
	if len(audiences) == 0 || slices.Contains(audiences, "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "apple notices: an audience is required")
	}
	if issuer == "" {
		issuer = appleIssuer
	}
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, errorx.Wrap(err, "oidc discovery", errorx.KindUnavailable)
	}
	// The audience is checked against the list below, and a notice does not
	// expire: an old one ends only the sign-ins before its own time.
	return &AppleNotices{audiences: audiences, now: time.Now, verifier: p.Verifier(&oidc.Config{
		SkipClientIDCheck: true, SkipExpiryCheck: true, SupportedSigningAlgs: []string{oidc.RS256},
	})}, nil
}

// Read checks raw's signature, issuer, audience and times, and answers
// what it tells, or ErrAppleNoticeRejected.
func (a *AppleNotices) Read(ctx context.Context, raw string) (AppleNotice, error) {
	rejected := func(cause error) (AppleNotice, error) {
		return AppleNotice{}, errorx.Wrap(ErrAppleNoticeRejected, cause.Error())
	}
	token, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return rejected(err)
	}
	if len(token.Audience) != 1 || !slices.Contains(a.audiences, token.Audience[0]) {
		return rejected(errorx.New(errorx.KindUnauthenticated, "audience"))
	}
	var claims struct {
		Events json.RawMessage `json:"events"`
	}
	if err := token.Claims(&claims); err != nil {
		return rejected(err)
	}
	event, err := appleEventOf(claims.Events)
	if err != nil {
		return rejected(err)
	}
	latest := a.now().Add(appleIssuedAtLeeway)
	at := event.at()
	if token.IssuedAt.IsZero() || token.IssuedAt.After(latest) || at.After(latest) {
		return rejected(errorx.New(errorx.KindUnauthenticated, "time"))
	}
	of, err := ProviderSignIn(string(SignInApple), AppleSubject(event.Subject))
	if err != nil {
		return rejected(err)
	}
	return AppleNotice{Event: event.Type, Of: of, At: at}, nil
}

type appleEvent struct {
	Type    string `json:"type"`
	Subject string `json:"sub"`
	Time    int64  `json:"event_time"`
}

// appleEventOf reads the claim Apple documents as an object, and as the
// JSON of one in a string too.
func appleEventOf(raw json.RawMessage) (appleEvent, error) {
	if bytes.HasPrefix(raw, []byte(`"`)) {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return appleEvent{}, err
		}
		raw = json.RawMessage(text)
	}
	var e appleEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		return appleEvent{}, err
	}
	if e.Type == "" || e.Subject == "" || e.Time <= 0 {
		return appleEvent{}, errorx.New(errorx.KindUnauthenticated, "event")
	}
	return e, nil
}

// firstMillisecond is past any time in seconds a notice gives, by three
// thousand years, and in milliseconds before Sign in with Apple began.
const firstMillisecond = 100_000_000_000

// at is when the event happened. Apple documents seconds, and a time that
// can only be of milliseconds is read as them.
func (e appleEvent) at() time.Time {
	if e.Time >= firstMillisecond {
		return time.UnixMilli(e.Time)
	}
	return time.Unix(e.Time, 0)
}
