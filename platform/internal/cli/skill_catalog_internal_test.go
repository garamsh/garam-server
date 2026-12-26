package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
)

// TestSkillCatalog_IsAnHTTPSAddressOrNothing holds that no address
// reads no list, and that the list is read over https alone.
func TestSkillCatalog_IsAnHTTPSAddressOrNothing(t *testing.T) {
	t.Setenv(string(envSkillCatalogURL), "")
	got, err := skillCatalog()
	require.NoError(t, err)
	assert.Nil(t, got)

	t.Setenv(string(envSkillCatalogURL), "https://dl.garam.test/catalog.json")
	got, err = skillCatalog()
	require.NoError(t, err)
	assert.NotNil(t, got)

	for _, address := range []string{
		"http://dl.garam.test/catalog.json", "file:///etc/passwd", "https:///catalog.json",
		"https://user:secret@dl.garam.test/catalog.json", "https://dl.garam.test/%zz",
	} {
		t.Setenv(string(envSkillCatalogURL), address)
		got, err := skillCatalog()
		assert.Nil(t, got, address)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%s: %v", address, err)
		assert.NotContains(t, err.Error(), "secret")
	}
}
