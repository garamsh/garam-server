package slackapp

import (
	"cmp"
	"context"
	"log/slog"
	"net/url"
	"regexp"
	"strings"

	"github.com/garamsh/garam/lib/grn"
)

// readMost is how many people a text is told the names of.
const readMost = 20

// marked is a piece of a text that Slack wrote in place of what was typed: a
// person, a channel, a group or a link (docs.slack.dev/messaging/formatting-message-text,
// read 2027-01-02).
var marked = regexp.MustCompile(`<([@#!]?)([^<>|]+)(?:\|([^<>]*))?>`)

// Readable answers texts of w as they were typed, for somebody who reads for
// every one of readers: a person by the name Slack says they have now, and a
// channel by the one way its name leaves garam (ADR-0478 decisions 8, 14).
func (c *Channels) Readable(ctx context.Context, w Workspace, texts []string, readers []grn.GRN) []string {
	ctx, cancel := context.WithTimeout(ctx, labelsWithin)
	defer cancel()
	people, rooms := map[string]string{w.BotUser: "@garam"}, map[string]string{}
	var channels []Channel
	for _, text := range texts {
		for _, m := range marked.FindAllStringSubmatch(text, -1) {
			switch id := m[2]; m[1] {
			case "@":
				if _, had := people[id]; !had {
					people[id] = "@someone"
					if len(people) <= readMost {
						people[id] = c.person(ctx, w, id)
					}
				}
			case "#":
				if _, had := rooms[id]; !had {
					rooms[id] = "a private channel"
					channels = append(channels, Channel{Slack: id})
				}
			}
		}
	}
	for i, l := range c.Labels(ctx, w, channels, readers) {
		if l.Name != "" {
			rooms[channels[i].Slack] = "#" + l.Name
		}
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = unescaped.Replace(marked.ReplaceAllStringFunc(text, func(piece string) string {
			m := marked.FindStringSubmatch(piece)
			switch m[1] {
			case "@":
				return people[m[2]]
			case "#":
				return rooms[m[2]]
			case "!":
				if m[3] != "" {
					return m[3]
				}
				name, _, _ := strings.Cut(m[2], "^")
				return "@" + name
			}
			// A link, as it was typed where Slack only completed it.
			if m[3] == "" || strings.HasSuffix(m[2], m[3]) {
				return cmp.Or(m[3], m[2])
			}
			return m[3] + " (" + m[2] + ")"
		}))
	}
	return out
}

// person is the name of an account in w after an "@".
func (c *Channels) person(ctx context.Context, w Workspace, id string) string {
	var answer slackPerson
	if err := c.once(w, "person "+id, func() error {
		refused, err := c.Ask(ctx, w, c.cfg.Methods.Person, url.Values{"user": {id}}, &answer)
		if err == nil && refused != "" {
			c.cfg.Logger.WarnContext(ctx, "Slack did not say who a person is", slog.String("org", w.Org.String()), slog.String("code", Word(refused)))
		}
		return err
	}); err != nil {
		c.unanswered(ctx, w, err)
	}
	if name := answer.name(); name != "" {
		return "@" + name
	}
	return "@someone"
}
