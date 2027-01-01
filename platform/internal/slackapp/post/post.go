// Package post is connection.Poster over Slack's Web API: a bot's posts to
// the channels it was given, as calls of the organization's connection of
// garam's own app (ADR-0478 decisions 10 to 12).
package post

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/botlook/picture"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam/lib/errorx"
)

// The tools of the connection.
const (
	ToolChannels = "list_channels"
	ToolPost     = "post_message"
)

// MethodPost is Slack's method that posts
// (docs.slack.dev/reference/methods/chat.postMessage, read 2027-01-01).
const MethodPost = "https://slack.com/api/chat.postMessage"

const (
	// within bounds a call, its waits included.
	within = time.Minute
	// answerWithin is what a post is left to be answered in: one that would
	// have less is not sent, since nobody could tell what came of it.
	answerWithin = 5 * time.Second
	// maxAnswer bounds what is read of an answer of Slack's.
	maxAnswer = 1 << 20
	// maxName is how much of a bot's name a post is shown under.
	maxName = 80
)

var (
	errArguments = errorx.New(errorx.KindInvalidArgument,
		"post_message takes the channel's ID from list_channels, a text that is not empty, and for an answer in a thread the thread that an earlier post_message answered, each once and nothing else")
	errNoArguments = errorx.New(errorx.KindInvalidArgument, "list_channels takes no arguments")
	// threadPattern is a message's time, which names it in its channel.
	threadPattern = regexp.MustCompile(`^[0-9]{1,16}\.[0-9]{1,9}$`)
)

// Config is what a Caller is made with.
type Config struct {
	Channels *slackapp.Channels
	// Switches says whether a bot is switched off.
	Switches connection.Switches
	// Method is where a post goes.
	Method string
	// Client is nil for one of this package's own.
	Client *http.Client
	// Picture is where the picture of that ID is opened.
	Picture func(id string) string
	Logger  *slog.Logger
}

// Caller posts for bots. It asks Slack nothing of a channel the bot was not
// given.
type Caller struct {
	channels *slackapp.Channels
	switches connection.Switches
	method   string
	client   http.Client
	picture  func(id string) string
	logger   *slog.Logger
}

var _ connection.Poster = (*Caller)(nil)

// New makes a Caller.
func New(cfg Config) *Caller {
	c := &Caller{channels: cfg.Channels, switches: cfg.Switches, method: cfg.Method, picture: cfg.Picture, logger: cfg.Logger}
	if cfg.Client != nil {
		c.client = *cfg.Client
	}
	// What is sent holds the app's token.
	c.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.logger == nil {
		c.logger = slog.New(slog.DiscardHandler)
	}
	return c
}

// Tools implements connection.Caller.
func (c *Caller) Tools(context.Context, connection.Endpoint) ([]connection.Tool, error) {
	return []connection.Tool{
		{Name: ToolChannels, Reads: true,
			Description: "List the Slack channels you can post in, each with the ID that post_message takes. A private channel whose name you are not told is called \"Private channel\".",
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)},
		{Name: ToolPost,
			Description: "Post a message to a Slack channel under your own name. Everybody in the channel reads it, guests and people who join later too. It is sent as plain letters: no formatting, no mention and no link preview. A text over 4,000 characters is sent as up to three messages.",
			InputSchema: json.RawMessage(`{"type":"object","required":["channel","text"],"additionalProperties":false,"properties":{` +
				`"channel":{"type":"string","description":"The channel's ID, from list_channels."},` +
				`"text":{"type":"string","description":"What to post."},` +
				`"thread":{"type":"string","description":"To answer in the thread of a message you posted: the thread that its post_message answered. Left out, the message starts one of its own."}}}`)},
	}, nil
}

// message is the arguments of post_message.
type message struct {
	Channel string  `json:"channel"`
	Text    string  `json:"text"`
	Thread  *string `json:"thread"`
}

// read reads arguments, whose members are some of names, each written as it
// is there and once. encoding/json alone takes a name in any case and the
// last of several, which is not what a person was shown.
func read(arguments json.RawMessage, into any, names ...string) error {
	d := json.NewDecoder(bytes.NewReader(arguments))
	if open, err := d.Token(); err != nil || open != json.Delim('{') {
		return errArguments
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		name, _ := key.(string)
		if seen[name] || !slices.Contains(names, name) {
			return errArguments
		}
		seen[name] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return err
		}
	}
	return json.Unmarshal(arguments, into)
}

func messageOf(arguments json.RawMessage) (message, error) {
	var m message
	if read(arguments, &m, "channel", "text", "thread") != nil || strings.TrimSpace(m.Text) == "" || m.Channel == "" ||
		m.Thread != nil && !threadPattern.MatchString(*m.Thread) {
		return message{}, errArguments
	}
	return m, nil
}

// given answers the channel m names as the bot was given it.
func (c *Caller) given(ctx context.Context, work connection.Work, m message) (slackapp.Given, error) {
	id, err := uuid.Parse(m.Channel)
	if err != nil {
		return slackapp.Given{}, connection.ErrNotGivenThere
	}
	all, err := c.channels.Given(ctx, work.Org, work.Bot)
	if err != nil {
		return slackapp.Given{}, err
	}
	for _, g := range all {
		if g.ID == id {
			return g, nil
		}
	}
	return slackapp.Given{}, connection.ErrNotGivenThere
}

// Given implements connection.Poster.
func (c *Caller) Given(ctx context.Context, work connection.Work, tool string, arguments json.RawMessage) error {
	switch tool {
	case ToolChannels:
		if read(arguments, &struct{}{}) != nil {
			return errNoArguments
		}
	case ToolPost:
		m, err := messageOf(arguments)
		if err != nil {
			return err
		}
		_, err = c.given(ctx, work, m)
		return err
	}
	return nil
}

// Judge implements connection.Poster.
func (c *Caller) Judge(ctx context.Context, work connection.Work, tool string, arguments json.RawMessage) (bool, error) {
	if tool != ToolPost {
		return false, nil
	}
	m, err := messageOf(arguments)
	if err != nil {
		return false, err
	}
	g, err := c.given(ctx, work, m)
	if err != nil {
		return false, err
	}
	_, asks, err := c.stands(ctx, work, g)
	return asks, err
}

// stands answers what g is now and whether a post there waits for a person
// whatever the bot's value: another company is in it that was not as it was
// given, or Slack does not say. It is connection.ErrNotGivenThere where
// Slack says that the app is not in it, and, for a registered bot, where it
// does not say that the bot's owner is in a private one.
func (c *Caller) stands(ctx context.Context, work connection.Work, g slackapp.Given) (slackapp.Face, bool, error) {
	face, err := c.channels.Face(ctx, work.Org, work.Bot)
	if err != nil {
		return slackapp.Face{}, false, err
	}
	facts, err := c.channels.FactsOf(ctx, g.Workspace, g.Channel)
	if err != nil {
		c.logger.WarnContext(ctx, "Slack did not say what a channel is, so a post there is asked",
			slog.String("org", work.Org.String()), slog.String("error", err.Error()))
		facts = slackapp.Facts{Private: true, Outside: true, AppIn: true}
	}
	if !facts.AppIn {
		return slackapp.Face{}, false, connection.ErrNotGivenThere
	}
	if facts.Private && !face.Owner.IsZero() {
		in, err := c.channels.IsIn(ctx, g.Workspace, g.Channel, face.Owner)
		if err != nil {
			return slackapp.Face{}, false, err
		}
		if !in {
			return slackapp.Face{}, false, connection.ErrNotGivenThere
		}
	}
	return face, facts.Outside && !g.OutsideWhenGiven, nil
}

// Call implements connection.Caller.
func (c *Caller) Call(ctx context.Context, at connection.Endpoint, work connection.Work, tool string,
	arguments json.RawMessage) connection.Answer {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	switch tool {
	case ToolChannels:
		return c.list(ctx, work)
	case ToolPost:
		return c.post(ctx, at.Token, work, arguments)
	}
	return never("there is no such tool")
}

// never is a call that Slack was not asked to do, and why.
func never(why string) connection.Answer {
	return connection.Answer{Outcome: connection.CallNeverRun, Words: why, Own: true}
}

// done is a call that was done, in the form a service's tool answers.
func done(text string, own bool) connection.Answer {
	result, err := json.Marshal(map[string]any{"content": []map[string]string{{"type": "text", "text": text}}})
	if err != nil {
		return connection.Answer{}
	}
	return connection.Answer{Outcome: connection.CallDone, Result: result, Own: own}
}

// list answers the channels the bot was given, by the names that everybody
// it works for may see: who asked in its run, and who registered it.
func (c *Caller) list(ctx context.Context, work connection.Work) connection.Answer {
	given, err := c.channels.Given(ctx, work.Org, work.Bot)
	if err != nil {
		return c.failed(ctx, work, err)
	}
	type listed struct {
		Channel string `json:"channel"`
		Name    string `json:"name"`
		Private bool   `json:"private"`
	}
	out := []listed{}
	if len(given) > 0 {
		face, err := c.channels.Face(ctx, work.Org, work.Bot)
		if err != nil {
			return c.failed(ctx, work, err)
		}
		readers := work.Askers
		if len(readers) > 0 && !face.Owner.IsZero() {
			readers = append(readers[:len(readers):len(readers)], face.Owner)
		}
		channels := make([]slackapp.Channel, len(given))
		for i, g := range given {
			channels[i] = g.Channel
		}
		for i, l := range c.channels.Labels(ctx, given[0].Workspace, channels, readers) {
			if l.Name == "" {
				l.Name = "Private channel"
			}
			out = append(out, listed{Channel: given[i].ID.String(), Name: l.Name, Private: l.Private})
		}
	}
	text, err := json.Marshal(out)
	if err != nil {
		return c.failed(ctx, work, err)
	}
	return done(string(text), false)
}

// failed is a call that garam could not hand over.
func (c *Caller) failed(ctx context.Context, work connection.Work, err error) connection.Answer {
	c.logger.ErrorContext(ctx, "a call of Slack was not handed over", slog.String("org", work.Org.String()),
		slog.String("error", err.Error()))
	return connection.Answer{Outcome: connection.CallNeverHandedOver}
}

func (c *Caller) post(ctx context.Context, token string, work connection.Work, arguments json.RawMessage) connection.Answer {
	m, err := messageOf(arguments)
	if err != nil {
		return never(err.Error())
	}
	g, face, refused := c.mayPost(ctx, work, m)
	if refused != nil {
		return *refused
	}
	return c.send(ctx, token, work, g, face, m)
}

// mayPost answers the channel m goes to and how the bot is shown there, as
// both are now, or what becomes of a post that may not be sent: the bot is
// switched off, it has the channel no more, or another company was let in
// since the call was decided.
func (c *Caller) mayPost(ctx context.Context, work connection.Work, m message) (slackapp.Given, slackapp.Face, *connection.Answer) {
	g, face, asks, err := c.now(ctx, work, m)
	var out connection.Answer
	switch {
	case errors.Is(err, connection.ErrBotOff), errors.Is(err, connection.ErrNotGivenThere):
		out = never(err.Error())
	case err != nil:
		out = c.failed(ctx, work, err)
	case asks && !work.Asked:
		out = never("another company is in the channel now: send it again, and a person is asked")
	default:
		return g, face, nil
	}
	return slackapp.Given{}, slackapp.Face{}, &out
}

// now reads the bot's switch, the channel it was given and stands.
func (c *Caller) now(ctx context.Context, work connection.Work, m message) (slackapp.Given, slackapp.Face, bool, error) {
	off, err := c.switches.SwitchedOff(ctx, work.Org, work.Bot)
	if err != nil {
		return slackapp.Given{}, slackapp.Face{}, false, err
	}
	if off {
		return slackapp.Given{}, slackapp.Face{}, false, connection.ErrBotOff
	}
	g, err := c.given(ctx, work, m)
	if err != nil {
		return slackapp.Given{}, slackapp.Face{}, false, err
	}
	face, asks, err := c.stands(ctx, work, g)
	return g, face, asks, err
}

// send posts m in its parts.
func (c *Caller) send(ctx context.Context, token string, work connection.Work, g slackapp.Given, face slackapp.Face,
	m message) connection.Answer {
	address, err := c.channels.Picture(ctx, g.Workspace, picture.Of(face.Look, work.Bot.String()))
	if err != nil {
		return c.failed(ctx, work, err)
	}
	parts, left := cut(m.Text)
	thread := ""
	if m.Thread != nil {
		thread = *m.Thread
	}
	first := ""
	for i, part := range parts {
		body := body{Channel: g.Slack, Text: part, Thread: thread, Name: shownName(face.Name),
			Picture: c.picture(hex.EncodeToString(address)), Parse: "none"}
		ts, answer := c.sendOne(ctx, token, work, m, g, body)
		if answer.Outcome != connection.CallDone {
			if i > 0 {
				// Sent again, the first would be there twice.
				return partly(i, len(parts), answer)
			}
			return answer
		}
		if i == 0 {
			first = ts
		}
	}
	says := "Posted."
	if len(parts) > 1 {
		says = fmt.Sprintf("Posted as %d messages.", len(parts))
	}
	if left > 0 {
		says += fmt.Sprintf(" The last %d characters did not fit and were left out.", left)
	}
	if thread == "" && threadPattern.MatchString(first) {
		says += " To answer in its thread, give thread \"" + first + "\"."
	}
	return done(says, true)
}

// partly is a text of which Slack took the first posted parts, and last is
// what came of the next: one that nobody can tell of may be there too.
func partly(posted, parts int, last connection.Answer) connection.Answer {
	words := fmt.Sprintf("%d of the %d parts were posted", posted, parts)
	if last.Outcome == connection.CallNotKnown {
		words = "at least " + words
	}
	return connection.Answer{Outcome: connection.CallNotKnown, Own: true, Words: words}
}

// body is a post as Slack takes one. It is `text` alone, and names no
// `link_names`.
type body struct {
	Channel     string `json:"channel"`
	Text        string `json:"text"`
	Thread      string `json:"thread_ts,omitempty"`
	Name        string `json:"username,omitempty"`
	Picture     string `json:"icon_url"`
	Parse       string `json:"parse"`
	Markdown    bool   `json:"mrkdwn"`
	UnfurlLinks bool   `json:"unfurl_links"`
	UnfurlMedia bool   `json:"unfurl_media"`
}

// sendOne posts b, of m, in its turn, and answers the message's time. Slack
// asking it to wait is waited for, while the call's minute lasts, and after
// every wait it is asked again whether the post may still be sent.
func (c *Caller) sendOne(ctx context.Context, token string, work connection.Work, m message, g slackapp.Given,
	b body) (string, connection.Answer) {
	notHanded := connection.Answer{Outcome: connection.CallNeverHandedOver}
	until, _ := ctx.Deadline()
	until = until.Add(-answerWithin)
	for {
		left := time.Until(until)
		if left <= 0 {
			return "", notHanded
		}
		wait, ok, err := c.channels.TakeTurn(ctx, g.ID, left)
		if err != nil {
			return "", c.failed(ctx, work, err)
		}
		if !ok || !sleep(ctx, wait) {
			return "", notHanded
		}
		if wait > 0 {
			if _, _, refused := c.mayPost(ctx, work, m); refused != nil {
				return "", *refused
			}
		}
		if time.Until(until) <= 0 {
			return "", notHanded
		}
		ts, held, answer := c.hand(ctx, token, g, b)
		if held == 0 {
			return ts, answer
		}
		if err := c.channels.HoldBack(ctx, g.ID, held); err != nil {
			return "", c.failed(ctx, work, err)
		}
	}
}

// sleep waits for d, and answers false where ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// brokeItself are the codes that say that Slack itself broke, so nobody can
// tell whether it posted.
var brokeItself = map[string]bool{"internal_error": true, "fatal_error": true, "request_timeout": true, "service_unavailable": true}

// hand hands b to Slack once. held is how long Slack said to wait, where it
// did, and then it certainly did not post.
func (c *Caller) hand(ctx context.Context, token string, g slackapp.Given, b body) (ts string, held time.Duration, _ connection.Answer) {
	notKnown := connection.Answer{Outcome: connection.CallNotKnown}
	raw, err := json.Marshal(b)
	if err != nil {
		return "", 0, connection.Answer{Outcome: connection.CallNeverHandedOver}
	}
	reached := false
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { reached = true }})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.method, bytes.NewReader(raw))
	if err != nil {
		return "", 0, connection.Answer{Outcome: connection.CallNeverHandedOver}
	}
	// A request that may have arrived is not sent again on a new connection.
	request.GetBody = nil
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := c.client.Do(request)
	if err != nil {
		if !reached {
			return "", 0, connection.Answer{Outcome: connection.CallNeverHandedOver}
		}
		return "", 0, notKnown
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusTooManyRequests {
		seconds, err := strconv.Atoi(response.Header.Get("Retry-After"))
		if err != nil || seconds < 1 {
			seconds = 1
		}
		return "", time.Duration(min(seconds, int(time.Hour/time.Second))) * time.Second, connection.Answer{}
	}
	var says struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
		TS    string `json:"ts"`
	}
	answered, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil || json.Unmarshal(answered, &says) != nil || says.OK == nil || response.StatusCode >= http.StatusInternalServerError {
		return "", 0, notKnown
	}
	if *says.OK {
		return says.TS, 0, connection.Answer{Outcome: connection.CallDone}
	}
	if slackapp.AppEnded(says.Error) {
		if err := c.channels.EndedIn(ctx, g.Workspace); err != nil {
			c.logger.ErrorContext(ctx, "a connection Slack ended was not ended", slog.String("org", g.Workspace.Org.String()),
				slog.String("error", err.Error()))
		}
	}
	outcome := connection.CallNeverRun
	if brokeItself[says.Error] {
		outcome = connection.CallNotKnown
	}
	return "", 0, connection.Answer{Outcome: outcome, Words: slackapp.Word(says.Error), Own: true}
}

// shownName is the name a post is shown under: the bot's, without what
// draws nothing or turns text around.
func shownName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > maxName {
		name = string(r[:maxName])
	}
	return name
}
