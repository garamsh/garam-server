package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
)

// The token of the recipients is sent in a URL: that of 100
// organizations stays under 4 KB, and reads back to where it was.
func TestRecipientToken_StaysShortAndReadsBack(t *testing.T) {
	last := contact.Place{
		At:   time.Date(2027, 1, 2, 3, 4, 5, 6000, time.UTC),
		Name: "a name that the token does not carry",
		ID:   personPrefix + uuid.NewString(),
	}
	at := newPlaces()
	for i := range 100 {
		at.set(fmt.Sprintf("grn:root/iam/organization/%d", i), recipientCursor(last))
	}

	token := at.token()
	assert.Less(t, len(token), 4096)
	read, err := placesOf(&token)
	require.NoError(t, err)
	place, err := recipientPlaceOf(read.after("grn:root/iam/organization/7"))
	require.NoError(t, err)
	assert.Equal(t, contact.Place{At: last.At, ID: last.ID}, place)
}
