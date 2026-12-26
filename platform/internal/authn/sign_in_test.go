package authn_test

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam/lib/grn"
)

// TestProviderSignIn_KnowsAFormerIdentifierByItsShape: only a subject
// that is what the provider's accounts had as their identifier names one.
func TestProviderSignIn_KnowsAFormerIdentifierByItsShape(t *testing.T) {
	apple := authn.AppleSubject("001234.abc.0042")
	for _, tc := range []struct{ provider, subject, former string }{
		{"google", "117421510527410544321", "grn:root/iam/user/117421510527410544321"},
		{"apple", apple, "grn:root/iam/user/" + apple},
		{"google", "usr-0123", ""},
		{"google", apple, ""},
		{"google", "local-ada", ""},
		{"apple", "117421510527410544321", ""},
		{"other", "117421510527410544321", ""},
	} {
		w, err := authn.ProviderSignIn(tc.provider, tc.subject)
		require.NoError(t, err)
		assert.Equal(t, authn.SignInKind(tc.provider), w.Kind)
		assert.Equal(t, sha256.Sum256([]byte(tc.subject)), w.Hash)
		if tc.former == "" {
			assert.Equal(t, grn.GRN{}, w.Former, "%s %s", tc.provider, tc.subject)
			continue
		}
		assert.Equal(t, tc.former, w.Former.String())
	}
	_, err := authn.ProviderSignIn("google", "")
	assert.ErrorIs(t, err, authn.ErrSubjectInvalid)
}

func TestUsernameSignIn_HoldsTheUsernameRule(t *testing.T) {
	w, err := authn.UsernameSignIn("ada-1")
	require.NoError(t, err)
	assert.Equal(t, authn.SignInUsername, w.Kind)
	assert.Equal(t, sha256.Sum256([]byte("ada-1")), w.Hash)
	assert.Equal(t, "grn:root/iam/user/local-ada-1", w.Former.String())
	for _, refused := range []string{"", "Ada", "a da", "ada@example.com", "ada/1", strings.Repeat("a", 200)} {
		_, err := authn.UsernameSignIn(refused)
		assert.ErrorIs(t, err, authn.ErrUsernameInvalid, refused)
	}
}
