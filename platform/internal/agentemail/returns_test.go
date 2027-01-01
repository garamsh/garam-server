package agentemail_test

import (
	"strings"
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

func TestParseReturn_SaysWhatIsAReportAndHowSureItIs(t *testing.T) {
	complaint := func(more string, to ...string) (agentemail.Return, bool) {
		var all []string
		for _, one := range to {
			all = append(all, `{"emailAddress":"`+one+`"}`)
		}
		return agentemail.ParseReturn([]byte(`{"notificationType":"Complaint","mail":{"messageId":"m"},"complaint":{` + more +
			`"feedbackId":"f-1","complainedRecipients":[` + strings.Join(all, ",") + `]}}`))
	}
	got, ok := complaint("", "a@x.test")
	assert.True(t, ok)
	assert.Equal(t, "f-1", got.Report)
	assert.False(t, got.Estimated)

	got, ok = complaint("", "a@x.test", "b@x.test")
	assert.True(t, ok)
	assert.True(t, got.Estimated, "the service does not know which reported")

	_, ok = complaint(`"complaintFeedbackType":"not-spam",`, "a@x.test")
	assert.False(t, ok)

	got, ok = complaint(`"complaintSubType":"OnAccountSuppressionList",`, "a@x.test", "b@x.test")
	assert.True(t, ok)
	assert.Equal(t, agentemail.ReturnBounce, got.Kind)
	assert.True(t, got.Suppressed)
	assert.False(t, got.Estimated)

	got, ok = agentemail.ParseReturn([]byte(`{"notificationType":"Bounce","mail":{"messageId":"m"},"bounce":{
		"bounceType":"Permanent","bounceSubType":"Suppressed","bouncedRecipients":[{"emailAddress":"a@x.test"}]}}`))
	assert.True(t, ok)
	assert.True(t, got.Suppressed)
}
