// Package orgevent owns what an organization's administrators read of
// what happened in it beyond the audit's policy writes and denials, and
// the mail an administrator sends to every member (ADR-0282).
//
// An event is read off the tables that hold the fact, and nothing is
// copied into a table of events: a member who joined, an invitation
// accepted, a bot registered or ended, and mail sent. What it names is
// the principal it concerns, so the list cannot drift from the records
// it summarises. An app that its owner took away leaves no record to read
// it off, so the uninstall keeps one (installation_endings).
package orgevent

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Limits.
const (
	// PageSize bounds how many events or mails one page holds.
	PageSize = 100
	// MaxSubjectChars and MaxBodyBytes bound one mail.
	MaxSubjectChars = 200
	MaxBodyBytes    = 32 << 10
)

// The columns a sealed mail is bound to, which the store that writes them
// and the resealing name.
const (
	ColumnSubject = "org_mail.subject"
	ColumnBody    = "org_mail.body"
)

// Sentinel errors.
var (
	ErrSubject  = errorx.NewWithCode(errorx.KindInvalidArgument, "mail.subject_invalid", "a mail's subject is one line of 1 to 200 characters", nil)
	ErrBody     = errorx.NewWithCode(errorx.KindInvalidArgument, "mail.body_invalid", "a mail is empty or longer than 32 KiB", nil)
	ErrEncoding = errorx.NewWithCode(errorx.KindInvalidArgument, "mail.encoding", "text is UTF-8 without control characters", nil)
)

// Kind says what an event is.
type Kind string

// The kinds of event.
const (
	MemberJoined       Kind = "member_joined"
	InvitationAccepted Kind = "invitation_accepted"
	BotRegistered      Kind = "bot_registered"
	BotEnded           Kind = "bot_ended"
	MailSent           Kind = "mail_sent"
	// BotModelLimit is a limit of a model route an org bot's calls
	// reached, as its cluster's egress gateway reported it (garam#3103).
	BotModelLimit Kind = "bot_model_limit"
	// The three of an app say why another organization's is no longer
	// installed (ADR-0422).
	AppDeleted      Kind = "app_deleted"
	AppUnpublished  Kind = "app_unpublished"
	AppOwnerDeleted Kind = "app_owner_deleted"
)

// Event is one thing that happened in the organization. Who is the
// principal it concerns: the member who joined or accepted, the owner
// of the bot registered or ended, the sender of the mail, the bot that
// reached a model limit, the organization that owned the app. Detail is
// the role a member came in with, the bot's name, the mail's subject, the
// app's name, or the route, model and limit.
type Event struct {
	ID      string
	Kind    Kind
	Who     grn.GRN
	WhoName string
	Detail  string
	At      time.Time
	// BotsLeft is how many bots stayed on the organization's clusters
	// when an app ended.
	BotsLeft int
}

// Mail is one mail an administrator sent to every member.
type Mail struct {
	ID         string
	Org        grn.GRN
	OrgName    string
	Sender     grn.GRN
	SenderName string
	Subject    string
	Body       string
	SentAt     time.Time
	// Recipients is how many members the send reached; it is set on the
	// answer to a send and zero on a read.
	Recipients int
}

// From is which organizations' mail is asked for: that of Org, or,
// where Org is zero, of every one but those of Except.
type From struct {
	Org    grn.GRN
	Except []grn.GRN
}

// Store keeps the mail and reads the events of the organizations.
type Store interface {
	// Events answers the events of org, newest first, after the one f
	// names.
	Events(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]Event, error)
	// SendMail keeps one mail from sender and one delivery for each
	// member of org at that moment who is not suspended there, in one
	// transaction.
	SendMail(ctx context.Context, org, sender grn.GRN, subject, body string) (Mail, error)
	// MailOf answers the mails sent to user from the organizations of
	// asks for, newest first, after the one f names.
	MailOf(ctx context.Context, user grn.GRN, of From, f listfilter.Filter) ([]Mail, error)
}

// Text answers s when it is UTF-8 without control characters other
// than, where multiline, line breaks and tabs.
func Text(s string, multiline bool) error {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		if multiline && (r == '\n' || r == '\t' || r == '\r') {
			return false
		}
		return r < 0x20 || r == 0x7f
	}) {
		return ErrEncoding
	}
	return nil
}

// Draft answers the subject and body of a mail trimmed and checked, or
// why it cannot be sent.
func Draft(subject, body string) (string, string, error) {
	if err := Text(subject, false); err != nil {
		return "", "", err
	}
	if err := Text(body, true); err != nil {
		return "", "", err
	}
	subject = strings.TrimSpace(subject)
	if n := utf8.RuneCountInString(subject); n < 1 || n > MaxSubjectChars {
		return "", "", ErrSubject
	}
	if strings.TrimSpace(body) == "" || len(body) > MaxBodyBytes {
		return "", "", ErrBody
	}
	return subject, body, nil
}
