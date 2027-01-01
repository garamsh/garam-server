package slackapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// slackWithin bounds each answer of Slack's that somebody waits for.
	slackWithin = 5 * time.Second
	// maxSlackAnswer bounds what is read of one.
	maxSlackAnswer = 1 << 20
)

// errAppEnded is that Slack ended the app's token in a workspace.
var errAppEnded = errors.New("slack ended the app in the workspace")

// AppEnded reports whether code, which Slack refused the app's token with,
// says that the app is in the workspace no more.
func AppEnded(code string) bool { return code == "token_revoked" || code == "account_inactive" }

// Word is one of Slack's error codes as garam repeats it, and "no code" for
// anything that is not of the form of one.
func Word(code string) string {
	if code == "" || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_") != "" || len(code) > 64 {
		return "no code"
	}
	return code
}

// bounded is client, or one of this package's own, as it asks Slack: what it
// sends holds the app's secret or its token, so it follows no redirect.
func bounded(client *http.Client) *http.Client {
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.Timeout = slackWithin
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// ask posts form to one of Slack's methods and reads its answer into out.
func ask(ctx context.Context, client *http.Client, method string, form url.Values, as func(*http.Request), out any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, method, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	as(request)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxSlackAnswer))
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, out) != nil {
		return fmt.Errorf("slack answered %d and no JSON", response.StatusCode)
	}
	return nil
}
