package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/grn"
)

func TestParseDeployments(t *testing.T) {
	valid := `{"codehub":{"server":"https://codehub.example.com","audience":"codehub"}}`
	for name, tc := range map[string]struct {
		raw     string
		refused bool
	}{
		"unset":                 {raw: ""},
		"one deployment":        {raw: valid},
		"not an object":         {raw: `[]`, refused: true},
		"text after the object": {raw: valid + `{}`, refused: true},
		"unknown member":        {raw: `{"codehub":{"server":"https://a.example","audience":"a","url":"x"}}`, refused: true},
		"not a slug":            {raw: `{"code hub":{"server":"https://a.example","audience":"a"}}`, refused: true},
		"http server":           {raw: `{"codehub":{"server":"http://a.example","audience":"a"}}`, refused: true},
		"server with a query":   {raw: `{"codehub":{"server":"https://a.example?x=1","audience":"a"}}`, refused: true},
		"no host":               {raw: `{"codehub":{"server":"https://:443","audience":"a"}}`, refused: true},
		"no audience":           {raw: `{"codehub":{"server":"https://a.example"}}`, refused: true},
		"reserved audience":     {raw: `{"codehub":{"server":"https://a.example","audience":"policy"}}`, refused: true},
		"a level of two":        {raw: `{"codehub":{"server":"https://a.example","audience":"a","level":2}}`},
		"a level of three":      {raw: `{"codehub":{"server":"https://a.example","audience":"a","level":3}}`, refused: true},
		"a negative level":      {raw: `{"codehub":{"server":"https://a.example","audience":"a","level":-1}}`, refused: true},
		"shared audience": {raw: `{"codehub":{"server":"https://a.example","audience":"a"},` +
			`"billing":{"server":"https://b.example","audience":"a"}}`, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := app.ParseDeployments([]byte(tc.raw), "policy")
			if tc.refused {
				require.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

type everyInstallationLive struct{}

func (everyInstallationLive) IsInstallationLive(context.Context, grn.GRN) (bool, error) {
	return true, nil
}

func TestDeployment_LevelIsWhatTheDeploymentDeclaresAndZeroOtherwise(t *testing.T) {
	deployments, err := app.ParseDeployments([]byte(`{"a":{"server":"https://a.example","audience":"a","level":2},`+
		`"b":{"server":"https://b.example","audience":"b"}}`), "policy")
	require.NoError(t, err)
	got := map[string]int{}
	for _, audience := range []string{"a", "b"} {
		d, err := deployments.Registered(context.Background(), everyInstallationLive{}, grn.Org("acme"), audience)
		require.NoError(t, err)
		got[audience] = d.Level()
	}
	assert.Equal(t, map[string]int{"a": app.LevelBound, "b": app.LevelUnaware}, got)
}
