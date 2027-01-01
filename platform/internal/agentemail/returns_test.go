package agentemail_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestParseReturn(t *testing.T) {
	key := uuid.New()
	tagged := `"mail":{"messageId":"m-1","tags":{"ses:operation":["SendRawEmail"],"send":["` + key.String() + `"]}}`
	got, ok := agentemail.ParseReturn([]byte(`{"eventType":"Bounce",` + tagged +
		`,"bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"kim@x.test"}]}}`))
	assert.True(t, ok)
	assert.Equal(t, agentemail.Return{Keys: []uuid.UUID{key}, ServiceID: "m-1",
		Kind: agentemail.ReturnBounce, Addresses: []string{"kim@x.test"}}, got)

	got, ok = agentemail.ParseReturn([]byte(`{"notificationType":"Complaint","mail":{"messageId":"m-2"},
		"complaint":{"complainedRecipients":[{"emailAddress":"lee@x.test"}]}}`))
	assert.True(t, ok)
	assert.Equal(t, agentemail.ReturnComplaint, got.Kind)
	assert.Equal(t, "m-2", got.ServiceID)

	for _, none := range []string{
		`{"eventType":"Bounce","bounce":{"bounceType":"Transient","bouncedRecipients":[{"emailAddress":"kim@x.test"}]}}`,
		`{"eventType":"Delivery"}`, `Successfully validated SNS topic.`,
	} {
		_, ok := agentemail.ParseReturn([]byte(none))
		assert.False(t, ok, none)
	}
}
