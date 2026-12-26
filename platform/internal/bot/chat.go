package bot

import (
	"sync"

	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// HoldChatPoll admits a poll of g's chat turns (ADR-0360), on the
// bounds of its mailbox and counted apart from it, since a bot's process
// holds a poll of each at once: past MailboxPollsPerBot a window or
// MailboxPollsHeld held it answers *operator.Exceeded, and otherwise
// what ends the hold.
func (s *service) HoldChatPoll(g grn.GRN) (func(), error) {
	if err := s.chatLimit.Check(g.String()); err != nil {
		return nil, err
	}
	if !s.chatPolls.take(g) {
		return nil, &operator.Exceeded{RetryAfter: mailboxRetryAfter}
	}
	var once sync.Once
	return func() { once.Do(func() { s.chatPolls.give(g) }) }, nil
}

// HoldChatWatch admits a request of g's process held on the turn it
// runs (ADR-0418 decision 4), counted apart from its polls: past
// ChatWatchesHeld held, or MailboxPollsPerBot a window, since one whose
// state differs from what it heard is answered at once, it answers
// *operator.Exceeded, and otherwise what ends the hold.
func (s *service) HoldChatWatch(g grn.GRN) (func(), error) {
	if err := s.chatWatchLimit.Check(g.String()); err != nil {
		return nil, err
	}
	if !s.chatWatches.take(g) {
		return nil, &operator.Exceeded{RetryAfter: mailboxRetryAfter}
	}
	var once sync.Once
	return func() { once.Do(func() { s.chatWatches.give(g) }) }, nil
}

// AdmitChatReport admits a report of the work of a chat turn of the bot
// g, counted apart from its polls and replies, so that none takes the
// place of an answer (ADR-0418 decision 3).
func (s *service) AdmitChatReport(g grn.GRN) error {
	return s.chatReports.Check(g.String())
}

// AdmitChatCall admits a call on g's chat turns that holds no poll, a
// reply, counting it against MailboxPollsPerBot with the chat's polls.
func (s *service) AdmitChatCall(g grn.GRN) error {
	return s.chatLimit.Check(g.String())
}
