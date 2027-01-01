package connection

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
)

// Workspace is a Slack workspace a connection of garam's Slack app is of:
// its ID and the app's own user in it.
type Workspace struct {
	ID      string
	BotUser string
}

// Slack's own form of the sign-in, which is not the OAuth standard's
// (ADR-0478 decision 1): permissions parted by commas, no PKCE, which
// Slack refuses of an app that did not turn it on for good
// (docs.slack.dev/reference/methods/oauth.v2.access, read 2027-01-01), and
// answers that say by `ok`, with any status, whether they are a refusal.

func slackAuthorizationURL(p Provider, c client, redirect, state string, scopes []string) (string, error) {
	u, err := url.Parse(p.Authorization)
	if err != nil {
		return "", errorx.Wrap(err, "the provider's authorization endpoint", errorx.KindInternal)
	}
	q := u.Query()
	q.Set("client_id", c.id)
	q.Set("redirect_uri", redirect)
	q.Set("state", state)
	q.Set("scope", strings.Join(scopes, ","))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// slackExchange trades a code for the app's token in the workspace it was
// installed in. ErrEnterprise is an installation that is of no one
// workspace, whose token nothing keeps or revokes.
func (o oauth) slackExchange(ctx context.Context, p Provider, c client, redirect, code string) (tokens, error) {
	var answer struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Scope       string `json:"scope"`
		BotUserID   string `json:"bot_user_id"`
		AppID       string `json:"app_id"`
		Team        *struct {
			ID string `json:"id"`
		} `json:"team"`
		Enterprise bool `json:"is_enterprise_install"`
		// Either is of an app that had its tokens rotated, which Slack turns
		// back for none.
		ExpiresIn    int64  `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
	}
	raw, err := o.slackAsk(ctx, p.Token, url.Values{"code": {code}, "redirect_uri": {redirect}}, c)
	if err != nil {
		return tokens{}, err
	}
	if json.Unmarshal(raw, &answer) != nil {
		return tokens{}, ErrProviderUnavailable
	}
	if answer.Enterprise || answer.Team == nil || answer.Team.ID == "" {
		return tokens{}, ErrEnterprise
	}
	if answer.AccessToken == "" || answer.TokenType != "bot" || answer.BotUserID == "" || answer.AppID != p.SlackApp.ID {
		return tokens{}, ErrProviderUnavailable
	}
	if answer.ExpiresIn != 0 || answer.RefreshToken != "" {
		return tokens{}, errRotated
	}
	return tokens{AccessToken: answer.AccessToken, Scope: strings.ReplaceAll(answer.Scope, ",", " "),
		account: accountOf(raw, "team.name"), workspace: &Workspace{ID: answer.Team.ID, BotUser: answer.BotUserID}}, nil
}

// errRotated refuses a token that ends within hours. garam's app keeps one
// until it is revoked, and nothing renews this one.
var errRotated = errorx.New(errorx.KindUnavailable, "garam's Slack app is set to rotate its tokens, and garam takes one that stays")

// slackEnded are the words Slack refuses a token with that is good no more.
var slackEnded = map[string]bool{"token_revoked": true, "account_inactive": true, "invalid_auth": true}

// slackTokenEnded asks Slack whether token is good no more.
func (o oauth) slackTokenEnded(ctx context.Context, p Provider, token string) (bool, error) {
	method, err := url.Parse(p.Token)
	if err != nil {
		return false, errorx.Wrap(err, "the provider's token endpoint", errorx.KindInternal)
	}
	// Slack's methods stand beside each other.
	_, refused, err := o.slackSays(ctx, method.JoinPath("../auth.test").String(), url.Values{"token": {token}}, client{})
	return slackEnded[refused], err
}

// slackRevoke ends token, and with it the app in its workspace.
func (o oauth) slackRevoke(ctx context.Context, p Provider, token string) error {
	_, err := o.slackAsk(ctx, p.Revocation, url.Values{"token": {token}}, client{})
	return err
}

// slackAsk is slackSays where any refusal is ErrProviderRefused.
func (o oauth) slackAsk(ctx context.Context, method string, form url.Values, c client) ([]byte, error) {
	raw, refused, err := o.slackSays(ctx, method, form, c)
	if err == nil && refused != "" {
		return nil, ErrProviderRefused
	}
	return raw, err
}

// slackSays posts form to one of Slack's methods and answers what it
// answered with `ok`, or else the word it refused with. Slack being away or
// asked too often is ErrProviderUnavailable.
func (o oauth) slackSays(ctx context.Context, method string, form url.Values, c client) (raw []byte, refused string, err error) {
	status, raw, err := o.post(ctx, method, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), c)
	if err != nil {
		return nil, "", err
	}
	if status >= http.StatusInternalServerError || status == http.StatusTooManyRequests {
		return nil, "", ErrProviderUnavailable
	}
	var answer struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &answer) != nil || !answer.OK {
		if answer.Error == "" {
			answer.Error = "nothing"
		}
		return nil, answer.Error, nil
	}
	return raw, "", nil
}
