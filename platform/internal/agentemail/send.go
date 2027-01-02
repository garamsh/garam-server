package agentemail

import (
	"net"
	"net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// The columns of the sealed texts of a send.
const (
	ColumnSend           = "email_sends.content"
	ColumnSendAttachment = "email_send_attachments.what"
	ColumnSendFileKey    = "email_send_attachments.file_key"
)

// WaitReason is why a send waits for the responsible person's press.
type WaitReason string

// The reasons, as the contract names them.
const (
	WaitAlwaysAsk       WaitReason = "always_ask"
	WaitNotSender       WaitReason = "not_sender"
	WaitSenderUnknown   WaitReason = "sender_unknown"
	WaitReplyToDiffers  WaitReason = "reply_to_differs"
	WaitAttachment      WaitReason = "attachment"
	WaitReadOthersEmail WaitReason = "read_others"
)

// Asking is what is known of the run a send is asked in. The zero value
// is a request that names no run.
type Asking struct {
	// Run is the bot's run the send is asked in, and empty for a request
	// that names none. PersonBegan and Outside are read of it again as the
	// send is recorded.
	Run string
	// PersonBegan says that a person's own words began the run.
	PersonBegan bool
	// Outside says that words from outside the organization are in it.
	Outside bool
	// Wrote holds the addresses, normalized, that a person wrote in
	// their own words in the run's conversation.
	Wrote map[string]bool
	// ReadOthers says that the run was also given email of somebody
	// else than the sender of the one it answers.
	ReadOthers bool
}

// Answered is the email a send answers, as the run was given it.
type Answered struct {
	// From is the sender's address, normalized.
	From string
	// Known says that garam verified the sender.
	Known bool
	// ReplyTo is the first Reply-To that differs from From, or empty.
	ReplyTo string
}

// Draft is what a bot asks to send, as far as the judgement reads it.
type Draft struct {
	// To holds the addresses, normalized.
	To          []string
	Attachments bool
	// Answers is the email it answers, or nil for a new one.
	Answers *Answered
}

// Normal answers an address in the form addresses are compared, shown
// and sent in: lowercase, with its domain in ASCII, so that no letter of
// another script reads as one of Latin.
func Normal(address string) string {
	address = strings.ToLower(strings.TrimSpace(address))
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return address
	}
	domain, err := idna.Lookup.ToASCII(address[at+1:])
	if err != nil {
		return address
	}
	return address[:at+1] + domain
}

// recipient answers a written address in the form it is sent to, and
// false for one that is not a mailbox of a named domain or that holds a
// character a reader does not see.
func recipient(written string) (string, bool) {
	written = strings.TrimSpace(written)
	if utf8.RuneCountInString(written) > MaxAddressRunes || strings.ContainsFunc(written, unseen) {
		return "", false
	}
	one := Normal(written)
	parsed, err := mail.ParseAddress(one)
	if err != nil || parsed.Name != "" || parsed.Address != one {
		return "", false
	}
	domain := one[strings.LastIndexByte(one, '@')+1:]
	if net.ParseIP(domain) != nil {
		return "", false
	}
	if _, err := idna.Lookup.ToASCII(domain); err != nil {
		return "", false
	}
	return one, true
}

// unseen is a control or formatting character, which shows as nothing.
func unseen(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// reorders is a character that changes the order the text around it is
// shown in, by which what a person reads is not what is written.
func reorders(r rune) bool {
	return unicode.Is(unicode.Bidi_Control, r)
}

// Judgment answers why the draft waits, or nothing where it goes at once.
// It reads the run and the draft and nothing the bot says of itself
// (ADR-0476 decision 14). The refusals of a send, which come before, are
// the caller's.
//
// Until every run bears the mark of ADR-0481, a run that no person's chat
// began waits whatever it sends.
func Judgment(policy Policy, asking Asking, d Draft) []WaitReason {
	var why []WaitReason
	add := func(r WaitReason) {
		if !slices.Contains(why, r) {
			why = append(why, r)
		}
	}
	if policy != PolicyAllow {
		add(WaitAlwaysAsk)
	}
	outsideSender := func(to string) bool {
		return d.Answers == nil || !d.Answers.Known || to != d.Answers.From
	}
	senderReason := WaitNotSender
	if d.Answers != nil && !d.Answers.Known {
		senderReason = WaitSenderUnknown
	}
	if !asking.PersonBegan {
		if slices.ContainsFunc(d.To, outsideSender) {
			add(senderReason)
		}
		if d.Answers != nil && d.Answers.ReplyTo != "" {
			add(WaitReplyToDiffers)
		}
		if d.Attachments {
			add(WaitAttachment)
		}
		if asking.ReadOthers {
			add(WaitReadOthersEmail)
		}
		if len(why) == 0 {
			add(WaitAlwaysAsk)
		}
		return why
	}
	if asking.Outside {
		for _, to := range d.To {
			if outsideSender(to) && !asking.Wrote[to] {
				add(senderReason)
			}
		}
		if asking.ReadOthers {
			add(WaitReadOthersEmail)
		}
	}
	return why
}
