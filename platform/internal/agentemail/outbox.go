package agentemail

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
)

// FromRow is the row of the address an email goes from. It is read from
// the store and never from a request (ADR-0476 decision 16).
type FromRow struct {
	Address string
	// Name is written beside the address.
	Name string
}

// OutFile is an attachment as it goes.
type OutFile struct {
	Name, Type string
	Content    []byte
}

// Outgoing is an email as it is handed to the service.
type Outgoing struct {
	// ID is the send's own, which is its Message-ID and the tag by
	// which what comes back finds it.
	ID      uuid.UUID
	To      []string
	Subject string
	// Text is the whole text, its last line included.
	Text        string
	Attachments []OutFile
	InReplyTo   string
	References  []string
	// Automatic says that no person's chat began the run.
	Automatic bool
	// Division is the organization's own division at the service.
	Division string
}

// Outbox hands an email to a mail service, once. It answers the ID the
// service gave, or empty where it gave none. ErrUnclear says that the
// service may have taken it; any other error, that it did not.
type Outbox interface {
	Send(ctx context.Context, from FromRow, m Outgoing) (string, error)
}

// ErrUnclear is a handing over whose outcome is not known.
var ErrUnclear = errorx.New(errorx.KindUnavailable, "whether the service took the email is not known")

// SenderName answers the name beside an address: the bot's and the
// organization's, without a character a header gives a meaning.
func SenderName(bot, org string) string {
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) || strings.ContainsRune("<>()[]:;@\\,\"", r) {
				return ' '
			}
			return r
		}, s)), " ")
	}
	parts := slices.DeleteFunc([]string{clean(bot), clean(org)}, func(s string) bool { return s == "" })
	return strings.Join(parts, " - ")
}

// Signed answers the text with its last line, which says that an AI of
// the organization wrote it, in the language the email is written in.
// Each of named that the text does not hold as a line of its own comes
// before that line, a paragraph each.
func Signed(org, subject, text string, named ...string) string {
	line := "This email was written by an AI of " + org + "."
	if strings.IndexFunc(subject+text, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) >= 0 {
		line = org + "의 AI가 쓴 메일입니다."
	}
	text = strings.TrimRight(text, " \t\r\n")
	held := strings.Split(text, "\n")
	for _, one := range named {
		if !slices.ContainsFunc(held, func(at string) bool { return strings.TrimSpace(at) == one }) {
			text = strings.TrimLeft(text+"\n\n"+one, "\n")
		}
	}
	return text + "\n\n" + line + "\n"
}
