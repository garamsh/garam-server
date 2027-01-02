package agentemail_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestJudgment(t *testing.T) {
	const sender, other = "kim@elsewhere.test", "lee@elsewhere.test"
	known := &agentemail.Answered{From: sender, Known: true}
	answer := agentemail.Draft{To: []string{sender}, Answers: known}
	withFile := agentemail.Draft{To: []string{sender}, Answers: known, Attachments: true}
	person := agentemail.Asking{PersonBegan: true}
	marked := agentemail.Asking{PersonBegan: true, Outside: true}
	byItself := agentemail.Asking{Outside: true}

	for name, tt := range map[string]struct {
		policy agentemail.Policy
		asking agentemail.Asking
		draft  agentemail.Draft
		why    []agentemail.WaitReason
	}{
		"a person's own send goes": {agentemail.PolicyAllow, person, agentemail.Draft{To: []string{other}, Attachments: true}, nil},
		"always ask waits":         {agentemail.PolicyAsk, person, answer, []agentemail.WaitReason{agentemail.WaitAlwaysAsk}},
		"a value not known asks":   {"", person, answer, []agentemail.WaitReason{agentemail.WaitAlwaysAsk}},
		"no run, to anybody":       {agentemail.PolicyAllow, agentemail.Asking{}, agentemail.Draft{To: []string{other}}, []agentemail.WaitReason{agentemail.WaitNotSender}},
		"by itself, even to the sender": {agentemail.PolicyAllow, byItself, answer,
			[]agentemail.WaitReason{agentemail.WaitAlwaysAsk}},
		"by itself, to a second address": {agentemail.PolicyAllow, byItself,
			agentemail.Draft{To: []string{sender, other}, Answers: known}, []agentemail.WaitReason{agentemail.WaitNotSender}},
		"by itself, a sender not known": {agentemail.PolicyAllow, byItself,
			agentemail.Draft{To: []string{sender}, Answers: &agentemail.Answered{From: sender}},
			[]agentemail.WaitReason{agentemail.WaitSenderUnknown}},
		"by itself, another Reply-To": {agentemail.PolicyAllow, byItself,
			agentemail.Draft{To: []string{sender}, Answers: &agentemail.Answered{From: sender, Known: true, ReplyTo: other}},
			[]agentemail.WaitReason{agentemail.WaitReplyToDiffers}},
		"by itself, an attachment": {agentemail.PolicyAllow, byItself, withFile, []agentemail.WaitReason{agentemail.WaitAttachment}},
		"by itself, after others' email": {agentemail.PolicyAllow, agentemail.Asking{ReadOthers: true}, answer,
			[]agentemail.WaitReason{agentemail.WaitReadOthersEmail}},
		"marked, to the sender":       {agentemail.PolicyAllow, marked, withFile, nil},
		"marked, to another":          {agentemail.PolicyAllow, marked, agentemail.Draft{To: []string{other}, Answers: known}, []agentemail.WaitReason{agentemail.WaitNotSender}},
		"marked, to one they wrote":   {agentemail.PolicyAllow, agentemail.Asking{PersonBegan: true, Outside: true, Wrote: map[string]bool{other: true}}, agentemail.Draft{To: []string{other}}, nil},
		"marked, after others' email": {agentemail.PolicyAllow, agentemail.Asking{PersonBegan: true, Outside: true, ReadOthers: true}, answer, []agentemail.WaitReason{agentemail.WaitReadOthersEmail}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.why, agentemail.Judgment(tt.policy, tt.asking, tt.draft))
		})
	}
}
