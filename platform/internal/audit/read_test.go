package audit_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam/lib/grn"
)

// TestReconstructSend_RefusesARowTheWriteSideCannotProduce holds the
// invariant Send keeps over what is read back: an authorized event
// names its message and a refused one names none.
func TestReconstructSend_RefusesARowTheWriteSideCannotProduce(t *testing.T) {
	sender := grn.New("acme", "bot", "one")
	recipient := grn.New("globex", "bot", "two")
	stored := time.Unix(100, 0)
	at := time.Unix(101, 0)

	ok, err := audit.ReconstructSend(sender, recipient, audit.DecisionAuthorized, "m", stored, at)
	require.NoError(t, err)
	id, when, has := ok.Message()
	assert.True(t, has)
	assert.Equal(t, "m", id)
	assert.True(t, stored.Equal(when))
	assert.True(t, at.Equal(ok.RecordedAt))

	refused, err := audit.ReconstructSend(sender, recipient, audit.DecisionRefused, "", time.Time{}, at)
	require.NoError(t, err)
	_, _, has = refused.Message()
	assert.False(t, has)

	_, err = audit.ReconstructSend(sender, recipient, audit.DecisionAuthorized, "", stored, at)
	assert.Error(t, err, "an authorized send without a message")
	_, err = audit.ReconstructSend(sender, recipient, audit.DecisionRefused, "m", stored, at)
	assert.Error(t, err, "a refused send with a message")
	_, err = audit.ReconstructSend(sender, recipient, audit.Decision("other"), "", stored, at)
	assert.Error(t, err, "a decision garam never writes")
}

func TestReconstructChange_NamesOnlyTheChangesGaramWrites(t *testing.T) {
	subject := grn.New("root", "user", "u")
	for _, c := range []audit.Change{audit.ChangeOrgCreated, audit.ChangeMemberAdded,
		audit.ChangeMemberRemoved, audit.ChangeMemberRoleChanged,
		audit.ChangeMemberSuspended, audit.ChangeMemberResumed} {
		_, err := audit.ReconstructChange(subject, c, "", "", time.Unix(1, 0))
		assert.NoError(t, err, string(c))
	}
	_, err := audit.ReconstructChange(subject, audit.Change("member_renamed"), "", "", time.Unix(1, 0))
	assert.Error(t, err)
}
