package agentemail_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestSenderName(t *testing.T) {
	assert.Equal(t, "Support - Acme", agentemail.SenderName("Support", "Acme"))
	assert.Equal(t, "Bot evil x.test Bcc - Acme", agentemail.SenderName("Bot <evil@x.test>,\r\nBcc:", "Acme\u202e"))
}

func TestSigned_SaysInTheEmailsLanguageThatAnAIWroteIt(t *testing.T) {
	assert.Equal(t, "Hello.\n\nThis email was written by an AI of Acme.\n", agentemail.Signed("Acme", "Hi", "Hello.\n\n"))
	assert.Equal(t, "안녕하세요.\n\nAcme의 AI가 쓴 메일입니다.\n", agentemail.Signed("Acme", "Hi", "안녕하세요."))
}
