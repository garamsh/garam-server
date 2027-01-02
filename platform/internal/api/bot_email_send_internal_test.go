package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

// Internal: emailSend is the one place a send is made into its answer,
// and what it leaves out of a cleared one is reached by no narrower door.

func TestEmailSend_SaysWhenItsContentWasDeletedAndAnswersNoneOfIt(t *testing.T) {
	at := time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)

	got := emailSend(agentemail.Send{State: agentemail.SendRefused, ContentDeletedAt: at})

	require.NotNil(t, got.ContentDeletedAt)
	assert.Equal(t, at, *got.ContentDeletedAt)
	assert.Nil(t, got.Subject)
	assert.Nil(t, got.Text)
	assert.Nil(t, got.To)
	assert.Nil(t, emailSend(agentemail.Send{State: agentemail.SendSent}).ContentDeletedAt)
}

// A person reads what is attached before pressing.
func TestEmailSend_SaysItsAttachmentsAreKept(t *testing.T) {
	got := emailSend(agentemail.Send{State: agentemail.SendWaiting, Files: []agentemail.SendFile{{Name: "a.txt"}}})

	require.NotNil(t, got.Attachments)
	require.Len(t, *got.Attachments, 1)
	require.NotNil(t, (*got.Attachments)[0].Kept)
	assert.True(t, *(*got.Attachments)[0].Kept)
}
