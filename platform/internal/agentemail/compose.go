package agentemail

import (
	"slices"
	"strings"
)

// Original is the email a send answers, as it was kept.
type Original struct {
	// From is its sender's address, and ReplyTo the first Reply-To that
	// differs from it, or empty, both normalized.
	From, ReplyTo string
	MessageID     string
	References    []string
}

// maxReferences bounds the IDs an answer names, the latest ones.
const maxReferences = 20

// Compose answers what a send says and to whom, as it is shown and as it
// goes (ADR-0482 decision 18). botName and orgName name the sender, and
// original is the email it answers, or nil. named are the lines the text
// is to hold before its last one.
func Compose(asked Asked, original *Original, botName, orgName string, named ...string) SendContent {
	out := SendContent{
		FromName: SenderName(botName, orgName),
		Subject:  strings.TrimSpace(asked.Subject),
		// SenderName of no bot is the organization's name, cleaned.
		Text: Signed(SenderName("", orgName), asked.Subject, asked.Text, named...),
	}
	for _, to := range asked.To {
		if to = Normal(to); !slices.Contains(out.To, to) {
			out.To = append(out.To, to)
		}
	}
	if original == nil {
		return out
	}
	// A press changes that From to the Reply-To, so where it is not
	// among the recipients there is no such choice.
	if slices.Contains(out.To, original.From) {
		out.ReplyTo = original.ReplyTo
	}
	if original.MessageID != "" {
		// They are kept as the letter's reader gives them, without the
		// brackets a header names an ID in.
		out.InReplyTo = "<" + original.MessageID + ">"
		all := append(slices.Clone(original.References), original.MessageID)
		for _, one := range all[max(0, len(all)-maxReferences):] {
			out.References = append(out.References, "<"+one+">")
		}
	}
	return out
}
