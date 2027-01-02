package agentemail_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestCompose_EndsEveryEmailWithTheLineAndNamesBotAndOrganization(t *testing.T) {
	got := agentemail.Compose(agentemail.Asked{Subject: "Hello", Text: "Dear Kim.\n\n"}, nil, "Support", `Acme <"KR">`)
	assert.Equal(t, "Dear Kim.\n\nThis email was written by an AI of Acme KR.\n", got.Text)
	assert.Equal(t, "Support - Acme KR", got.FromName)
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

func TestCompose_OffersNoReplyToWhereTheSenderIsNotSentTo(t *testing.T) {
	got := agentemail.Compose(agentemail.Asked{To: []string{"park@x.test"}},
		&agentemail.Original{From: "kim@x.test", ReplyTo: "lee@x.test"}, "b", "o")

	assert.Empty(t, got.ReplyTo)
}
