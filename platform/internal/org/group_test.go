package org_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/org"
)

func TestGroupPlace_Check(t *testing.T) {
	for _, tc := range []struct {
		name  string
		place org.GroupPlace
		want  error
	}{
		{"no such parent", org.GroupPlace{Height: 1}, org.ErrGroupParentNotFound},
		{"under itself or one beneath", org.GroupPlace{ParentLevel: 2, Height: 1, ParentBeneath: true}, org.ErrGroupParentBeneath},
		{"a new one at the fifth level", org.GroupPlace{ParentLevel: 4}, nil},
		{"a new one at the sixth", org.GroupPlace{ParentLevel: 5}, org.ErrGroupTooDeep},
		{"the lowest beneath it at the fifth", org.GroupPlace{ParentLevel: 2, Height: 3}, nil},
		{"the lowest beneath it at the sixth", org.GroupPlace{ParentLevel: 3, Height: 3}, org.ErrGroupTooDeep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.ErrorIs(t, tc.place.Check(), tc.want)
		})
	}
}
