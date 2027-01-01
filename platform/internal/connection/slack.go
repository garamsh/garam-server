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
	return tokens{AccessToken: answer.AccessToken, Scope: strings.ReplaceAll(answer.Scope, ",", " "),
		account: accountOf(raw, "team.name"), workspace: &Workspace{ID: answer.Team.ID, BotUser: answer.BotUserID}}, nil
}

// slackRevoke ends token, and with it the app in its workspace.
func (o oauth) slackRevoke(ctx context.Context, p Provider, token string) error {
	_, err := o.slackAsk(ctx, p.Revocation, url.Values{"token": {token}}, client{})
	return err
}

// slackAsk posts form to one of Slack's methods and answers what it
// answered with `ok`. Any other answer is ErrProviderRefused, but for
// Slack being away or asked too often, which is ErrProviderUnavailable.
func (o oauth) slackAsk(ctx context.Context, method string, form url.Values, c client) ([]byte, error) {
	status, raw, err := o.post(ctx, method, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), c)
	if err != nil {
		return nil, err
	}
	if status >= http.StatusInternalServerError || status == http.StatusTooManyRequests {
		return nil, ErrProviderUnavailable
	}
	var answer struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(raw, &answer) != nil || !answer.OK {
		return nil, ErrProviderRefused
	}
	return raw, nil
}
