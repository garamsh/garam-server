package slackapp

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Endpoints are the addresses of Slack's own sign-in and of its method that
// answers a person's name.
type Endpoints struct {
	Issuer, Authorize, Token, Keys, Person string
}

// SlackEndpoints are Slack's (docs.slack.dev/authentication/sign-in-with-slack,
// read 2027-01-01).
var SlackEndpoints = Endpoints{
	Issuer:    "https://slack.com",
	Authorize: "https://slack.com/openid/connect/authorize",
	Token:     "https://slack.com/api/openid.connect.token",
	Keys:      "https://slack.com/openid/connect/keys",
	Person:    "https://slack.com/api/users.info",
}

// SignIn is the app as a client of Slack's sign-in.
type SignIn struct {
	ClientID     string
	ClientSecret string
	// Redirect is where Slack sends the browser back to.
	Redirect  string
	Endpoints Endpoints
	// Client is nil for one of this package's own.
	Client *http.Client
}

type signIn struct {
	SignIn
	verifier *oidc.IDTokenVerifier
}

func newSignIn(s SignIn, now func() time.Time) signIn {
	s.Client = bounded(s.Client)
	// The context of the key set carries its client alone; each key is read
	// in the context it is asked for in.
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), s.Client), s.Endpoints.Keys)
	return signIn{SignIn: s, verifier: oidc.NewVerifier(s.Endpoints.Issuer, keys, &oidc.Config{ClientID: s.ClientID, Now: now})}
}

// address is where a member signs in to Slack. It names the workspace,
// which Slack does not say that it holds the person to.
func (s signIn) address(team, state, nonce string) string {
	q := url.Values{"response_type": {"code"}, "scope": {oidc.ScopeOpenID}, "client_id": {s.ClientID},
		"redirect_uri": {s.Redirect}, "team": {team}, "state": {state}, "nonce": {nonce}}
	return s.Endpoints.Authorize + "?" + q.Encode()
}

// person is who signed in, by Slack's IDs.
type person struct{ team, user string }

// whoSignedIn trades code for Slack's word of who signed in, and holds it to
// Slack's keys, this app, now and the nonce that was sent. Anything that
// does not hold is ErrNoAnswer, which wraps why. The access token that comes
// with it is dropped.
func (s signIn) whoSignedIn(ctx context.Context, code string, nonce []byte) (person, error) {
	var answer struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		IDToken string `json:"id_token"`
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {s.Redirect}}
	if err := ask(ctx, s.Client, s.Endpoints.Token, form, func(r *http.Request) {
		r.SetBasicAuth(url.QueryEscape(s.ClientID), url.QueryEscape(s.ClientSecret))
	}, &answer); err != nil {
		return person{}, noAnswer(err)
	}
	if !answer.OK {
		return person{}, noAnswer(fmt.Errorf("the code was refused: %s", Word(answer.Error)))
	}
	token, err := s.verifier.Verify(oidc.ClientContext(ctx, s.Client), answer.IDToken)
	if err != nil {
		return person{}, noAnswer(err)
	}
	var claims struct {
		Team string `json:"https://slack.com/team_id"`
		User string `json:"https://slack.com/user_id"`
	}
	if err := token.Claims(&claims); err != nil {
		return person{}, noAnswer(err)
	}
	if subtle.ConstantTimeCompare(digest(token.Nonce), nonce) != 1 {
		return person{}, noAnswer(errors.New("the nonce is another's"))
	}
	if claims.Team == "" || claims.User == "" {
		return person{}, noAnswer(errors.New("no workspace or no person is named"))
	}
	return person{team: claims.Team, user: claims.User}, nil
}

// nameOf is the name the person has in the workspace of the app's token.
func (s signIn) nameOf(ctx context.Context, token, user string) (string, error) {
	var answer struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		slackPerson
	}
	if err := ask(ctx, s.Client, s.Endpoints.Person, url.Values{"user": {user}}, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
	}, &answer); err != nil {
		return "", err
	}
	switch {
	case AppEnded(answer.Error):
		return "", errAppEnded
	case !answer.OK:
		return "", fmt.Errorf("slack refused a person's name: %s", Word(answer.Error))
	}
	return answer.name(), nil
}

// slackPerson is a person as Slack writes one.
type slackPerson struct {
	User struct {
		RealName string `json:"real_name"`
		Profile  struct {
			DisplayName string `json:"display_name"`
			RealName    string `json:"real_name"`
		} `json:"profile"`
	} `json:"user"`
}

// name is the one they chose, or else their whole one.
func (p slackPerson) name() string {
	for _, name := range []string{p.User.Profile.DisplayName, p.User.Profile.RealName, p.User.RealName} {
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}
	return ""
}

// unanswered is ErrNoAnswer, and why for a log alone.
type unanswered struct{ why error }

func noAnswer(why error) error { return &unanswered{why} }

func (u *unanswered) Error() string { return ErrNoAnswer.Error() }
func (u *unanswered) Unwrap() error { return ErrNoAnswer }
