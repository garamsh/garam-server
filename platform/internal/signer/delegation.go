package signer

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// MaxDelegationLifetime is the longest a bot's token may live
// (ADR-0362 decision 2).
const MaxDelegationLifetime = 600 * time.Second

// MaxActorDepth is how deep a delegation's `act` may nest, its own
// actor counted (ADR-0362 decision 2).
const MaxActorDepth = 4

// SubjectProfileAIAgent is the `sub_profile` of the actor a delegation
// names.
const SubjectProfileAIAgent = "ai_agent"

// thumbprintBytes is the length of an RFC 7638 SHA-256 thumbprint.
const thumbprintBytes = 32

// Actor is an `act` member a delegation carries inside its own, copied
// from the token it was exchanged from (RFC 8693 §4.1). It is a record
// no decision of garam reads: each level names its `iss` and `sub`, and
// is otherwise copied and not interpreted.
type Actor struct {
	Issuer         string `json:"iss"`
	Subject        string `json:"sub"`
	SubjectProfile string `json:"sub_profile,omitempty"`
	Actor          *Actor `json:"act,omitempty"`
}

// Delegation is the claims of a bot's token (ADR-0362 decision 2): the
// owner the bot acts for as Subject and the bot as Actor. Every field
// is required but SessionID, Org and PriorActor, each carried only
// where set.
type Delegation struct {
	Issuer string
	// Subject is the owner's GRN, a person's or an organization's.
	Subject string
	// Audience is the one service the token is for.
	Audience string
	IssuedAt time.Time
	// Lifetime is at least a second and at most
	// [MaxDelegationLifetime].
	Lifetime time.Duration
	JTI      string
	// ClientID is the device that asked: a cluster's instance GRN or a
	// desktop's registered client.
	ClientID string
	// SessionID is the desktop session the token was exchanged from.
	SessionID string
	// Org is the organization the bot is under.
	Org string
	// Scope is the audience's action names granted, at least one.
	Scope []string
	// Actor is the bot's GRN, the `act.sub` the issuer signs as its own.
	Actor string
	// PriorActor is the `act` of the token exchanged from, nested inside
	// Actor's.
	PriorActor *Actor
	// KeyThumbprint is `cnf.jkt`, the RFC 7638 SHA-256 thumbprint of
	// the key the token is bound to, base64url.
	KeyThumbprint string
	// Errand is the ID of the errand the token is for and Run the number
	// of its run, carried together or not at all (ADR-0395 decision 12).
	Errand string
	Run    int
	// BotRun is the ID of the run of an organization's bot the token is
	// for (ADR-0475 decision 3), empty where it names none. No token has
	// both it and Errand.
	BotRun string
}

// delegationPayload is a delegation's JSON body.
type delegationPayload struct {
	Issuer    string       `json:"iss"`
	Subject   string       `json:"sub"`
	Audience  string       `json:"aud"`
	IssuedAt  int64        `json:"iat"`
	Expires   int64        `json:"exp"`
	JTI       string       `json:"jti"`
	ClientID  string       `json:"client_id"`
	SessionID string       `json:"sid,omitempty"`
	Org       string       `json:"org,omitempty"`
	Scope     string       `json:"scope"`
	Act       Actor        `json:"act"`
	Cnf       confirmation `json:"cnf"`
	Errand    string       `json:"errand,omitempty"`
	Run       int          `json:"run,omitempty"`
	BotRun    string       `json:"bot_run,omitempty"`
}

// confirmation is the `cnf` claim (RFC 7800, RFC 9449 §6).
type confirmation struct {
	JKT string `json:"jkt"`
}

// SignDelegation returns the compact token for d, refusing a
// delegation that names no actor or no key, outlives
// [MaxDelegationLifetime] or nests its actor past [MaxActorDepth].
// The issuer is the actor's `iss` and [SubjectProfileAIAgent] its
// `sub_profile`.
func (k *Key) SignDelegation(d Delegation) (string, error) {
	switch {
	case d.Issuer == "" || d.Subject == "" || d.Audience == "":
		return "", errorx.New(errorx.KindInvalidArgument, "signer: iss, sub and aud are required")
	case d.Actor == "":
		return "", errorx.New(errorx.KindInvalidArgument, "signer: a delegation names its actor")
	case !isThumbprint(d.KeyThumbprint):
		return "", errorx.New(errorx.KindInvalidArgument, "signer: cnf.jkt is not a SHA-256 key thumbprint")
	case d.JTI == "" || d.ClientID == "":
		return "", errorx.New(errorx.KindInvalidArgument, "signer: jti and client_id are required")
	case !validScope(d.Scope):
		return "", errorx.New(errorx.KindInvalidArgument, "signer: scope is one or more scope tokens")
	case (d.Errand == "") != (d.Run == 0) || d.Run < 0:
		return "", errorx.New(errorx.KindInvalidArgument, "signer: an errand is named with its run")
	case d.Errand != "" && d.BotRun != "":
		return "", errorx.New(errorx.KindInvalidArgument, "signer: a token is for an errand or for a bot's run")
	case d.Lifetime < time.Second:
		return "", errorx.New(errorx.KindInvalidArgument, "signer: lifetime is under a second")
	case d.Lifetime > MaxDelegationLifetime:
		return "", errorx.New(errorx.KindInvalidArgument, "signer: lifetime is over 600 seconds")
	}
	depth := 1
	for prior := d.PriorActor; prior != nil; prior = prior.Actor {
		if prior.Issuer == "" || prior.Subject == "" {
			return "", errorx.New(errorx.KindInvalidArgument, "signer: a nested actor names its iss and sub")
		}
		depth++
	}
	if depth > MaxActorDepth {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: act nests past four")
	}
	issued := d.IssuedAt.Unix()
	return k.signPayload(delegationPayload{
		Issuer:    d.Issuer,
		Subject:   d.Subject,
		Audience:  d.Audience,
		IssuedAt:  issued,
		Expires:   issued + int64(d.Lifetime/time.Second),
		JTI:       d.JTI,
		ClientID:  d.ClientID,
		SessionID: d.SessionID,
		Org:       d.Org,
		Scope:     strings.Join(d.Scope, " "),
		Act: Actor{
			Issuer:         d.Issuer,
			Subject:        d.Actor,
			SubjectProfile: SubjectProfileAIAgent,
			Actor:          d.PriorActor,
		},
		Cnf:    confirmation{JKT: d.KeyThumbprint},
		Errand: d.Errand,
		Run:    d.Run,
		BotRun: d.BotRun,
	})
}

// isThumbprint reports whether s is a SHA-256 thumbprint in unpadded
// base64url, as RFC 9449 §6.1 writes `jkt`.
func isThumbprint(s string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(raw) == thumbprintBytes
}

// validScope reports whether scope holds at least one token and each
// is an RFC 6749 §3.3 scope-token, so joining them with spaces is
// read back as the same list.
func validScope(scope []string) bool {
	if len(scope) == 0 {
		return false
	}
	for _, token := range scope {
		if token == "" {
			return false
		}
		for i := 0; i < len(token); i++ {
			c := token[i]
			if c < 0x21 || c > 0x7e || c == '"' || c == '\\' {
				return false
			}
		}
	}
	return true
}
