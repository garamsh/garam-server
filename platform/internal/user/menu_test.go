package user_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/user"
)

func TestCoworkMenu_Check(t *testing.T) {
	ids := func(n int) *[]string {
		out := make([]string, n)
		for i := range out {
			out[i] = strconv.Itoa(i)
		}
		return &out
	}
	for _, tc := range []struct {
		name    string
		menu    user.CoworkMenu
		refused bool
	}{
		{name: "full lists", menu: user.CoworkMenu{Order: ids(500), Collapsed: ids(500), Hidden: ids(500), Favorites: ids(100)}},
		{name: "a long order", menu: user.CoworkMenu{Order: ids(501)}, refused: true},
		{name: "a long collapsed", menu: user.CoworkMenu{Collapsed: ids(501)}, refused: true},
		{name: "a long hidden", menu: user.CoworkMenu{Hidden: ids(501)}, refused: true},
		{name: "a long favorites", menu: user.CoworkMenu{Favorites: ids(101)}, refused: true},
		{name: "an empty ID", menu: user.CoworkMenu{Order: &[]string{""}}, refused: true},
		{name: "a long ID", menu: user.CoworkMenu{Order: &[]string{strings.Repeat("a", 65)}}, refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.refused, tc.menu.Check() != nil)
		})
	}
}
