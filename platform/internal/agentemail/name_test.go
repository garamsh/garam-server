package agentemail_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestName_RefusesWhatNobodyElseMayConnect(t *testing.T) {
	for what, c := range map[string]struct {
		given, own string
		refused    bool
	}{
		"a domain":                        {given: "acme.co.kr"},
		"a suffix":                        {given: "co.kr", refused: true},
		"a suffix of a host's":            {given: "github.io", refused: true},
		"a name under one":                {given: "acme.github.io"},
		"our own, written in its letters": {given: "xn--bj0bj06e.example", own: "한글.example", refused: true},
		"our own, with its last dot":      {given: "own.example", own: "Own.Example.", refused: true},
		"another than our own":            {given: "acme.example", own: "own.example"},
	} {
		t.Run(what, func(t *testing.T) {
			_, err := agentemail.Name(c.given, c.own)

			assert.Equal(t, c.refused, err != nil, "%v", err)
		})
	}
}
