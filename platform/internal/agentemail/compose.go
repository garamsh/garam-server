package agentemail

import (
	"slices"
	"strings"
	"unicode"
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
// original is the email it answers, or nil.
func Compose(asked Asked, original *Original, botName, orgName string) SendContent {
	org := name(orgName)
	out := SendContent{
		FromName: strings.TrimSpace(name(botName) + " (" + org + ")"),
		Subject:  strings.TrimSpace(asked.Subject),
		Text:     strings.TrimRight(asked.Text, " \t\r\n") + "\n\n" + aiLine(asked.Subject+asked.Text, org),
	}
	for _, to := range asked.To {
		if to = Normal(to); !slices.Contains(out.To, to) {
			out.To = append(out.To, to)
		}
	}
	if original == nil {
		return out
	}
	out.ReplyTo = original.ReplyTo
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

// name is a name as a From can carry it, with no character a header gives
// a meaning (ADR-0476 decision 16).
func name(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || strings.ContainsRune(`"<>()[]:;@\,`, r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// aiLine says that an AI of the organization wrote the email, in Korean
// where the email is written in it, and in English otherwise.
func aiLine(written, org string) string {
	if strings.ContainsFunc(written, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
		return "이 이메일은 " + org + "의 AI가 작성했습니다."
	}
	return "An AI of " + org + " wrote this email."
}
