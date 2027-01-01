package agentemail

import (
	"slices"
	"strings"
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
	// PersonBegan says that a person's chat turn began the run.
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

// Normal answers an address in the form addresses are compared in.
func Normal(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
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
