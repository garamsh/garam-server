package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// TestInstanceDeclaration_ABotIsDeclaredOnlyForAClusterAtRelease0180
// holds ADR-0431 decision 2: a Bot is declared or changed only where
// the latest report names release 0.18.0 or later, and nothing refused
// is stored. A Workspace is not held to it.
func TestInstanceDeclaration_ABotIsDeclaredOnlyForAClusterAtRelease0180(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reported string
		taken    bool
	}{
		{"no release reported", "", false},
		{"an earlier release", "0.16.0", false},
		{"the release itself", "0.18.0", true},
		{"a later release", "0.19.0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			owner, _, instanceGRN, path := declaringOrg(t, f)
			place, err := grn.Parse(instanceGRN)
			require.NoError(t, err)
			// The report keeps its model route, so only the release it
			// names decides.
			if tc.reported == "" {
				delete(f.reports.kept, instanceGRN)
			} else {
				f.reports.kept[instanceGRN].Report.Connector.Definitions = &bot.ReportDefinitions{Release: tc.reported}
			}

			rec := f.do(t, "PUT", path+"/reviewer", declarationWrite("reviewer"), owner)
			if tc.taken {
				require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
				return
			}
			require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
			problem := decodeBody[apigen.Error](t, rec)
			require.NotNil(t, problem.Reason)
			assert.Equal(t, bot.ReasonClusterUpdateNeeded, *problem.Reason)
			held, err := f.declared.ListDeclarations(testCtx(t), place)
			require.NoError(t, err)
			assert.Empty(t, held, "nothing refused is written")

			rec = f.do(t, "PUT", path+"/files", `{"object":{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace",`+
				`"metadata":{"namespace":"team-a","name":"files"},"spec":{}}}`, owner)
			assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		})
	}
}
