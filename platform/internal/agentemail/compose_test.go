package agentemail_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestCompose_EndsEveryEmailWithTheLineInItsLanguage(t *testing.T) {
	english := agentemail.Compose(agentemail.Asked{Subject: "Hello", Text: "Dear Kim.\n\n"}, nil, "Support", "Acme")
	assert.Equal(t, "Dear Kim.\n\nAn AI of Acme wrote this email.", english.Text)
	korean := agentemail.Compose(agentemail.Asked{Subject: "Re: 견적", Text: "ok"}, nil, "지원", "에크미")
	assert.Equal(t, "ok\n\n이 이메일은 에크미의 AI가 작성했습니다.", korean.Text)
	assert.Equal(t, "지원 (에크미)", korean.FromName)
}

func TestCompose_LeavesNoCharacterAHeaderReadsInTheSendersName(t *testing.T) {
	got := agentemail.Compose(agentemail.Asked{}, nil, "A\r\nBcc: x@y.test <b>\u202e", `Acme "Inc", (KR)`)
	assert.Equal(t, "A Bcc x y.test b (Acme Inc KR)", got.FromName)
}

func TestCompose_AnswersTheEmailWithItsLatestReferences(t *testing.T) {
	var before []string
	for i := range 30 {
		before = append(before, strconv.Itoa(i)+"@x.test")
	}
	got := agentemail.Compose(agentemail.Asked{To: []string{" Kim@X.test ", "kim@x.test"}},
		&agentemail.Original{From: "kim@x.test", ReplyTo: "lee@x.test", MessageID: "30@x.test", References: before},
		"b", "o")

	assert.Equal(t, []string{"kim@x.test"}, got.To)
	assert.Equal(t, "lee@x.test", got.ReplyTo)
	assert.Equal(t, "<30@x.test>", got.InReplyTo)
	assert.Len(t, got.References, 20)
	assert.Equal(t, "<30@x.test>", got.References[19])
	assert.Equal(t, "<11@x.test>", got.References[0])
}
