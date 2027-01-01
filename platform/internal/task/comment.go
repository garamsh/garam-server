package task

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	rules "github.com/garamsh/garam/lib/task"
)

// CommentDigest is what a comment's first body says, kept with it: the
// same comment sent again has the same one, whatever it says by then.
func CommentDigest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// CheckChange refuses what by may not make say body instead.
func (s State) CheckChange(by Actor, there Comment, body string) error {
	if there.By != by.ID {
		return rules.ErrCommentAuthor
	}
	if there.Unreadable {
		return errUnreadable
	}
	return s.CheckComment(by, body)
}

// CheckComment refuses what by may not say of the task: what is no
// comment, a mention of somebody who is not in it, and from a bot that
// may not message people, a mention of somebody it does not name as a
// party.
func (s State) CheckComment(by Actor, body string) error {
	if err := rules.CheckComment(body, func(who string) bool { return slices.Contains(s.People, who) }); err != nil {
		return err
	}
	parties := s.Head.Parties()
	mentioned := rules.Mentions(body)
	for _, who := range mentioned {
		// A run sends no message, so it names no more than a bot without
		// that right: its owner and the task's parties.
		if by.Under != nil && who != by.ID && !slices.Contains(parties, who) {
			return ErrMessage
		}
		if err := by.MayBring(who, parties); err != nil {
			return err
		}
	}
	return by.admit(parties, mentioned...)
}
