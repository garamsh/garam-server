package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func TestStaffReaders_AreAccountsAndNothingElse(t *testing.T) {
	first, second := grn.New(grn.RootOwner, "user", "usr-0"), grn.New(grn.RootOwner, "user", "usr-1")
	for value, want := range map[string][]grn.GRN{
		"":                                      nil,
		first.String():                          {first},
		first.String() + ", " + second.String(): {first, second},
	} {
		t.Setenv(string(envStaffReaders), value)
		got, err := staffReaders()
		require.NoError(t, err, value)
		assert.Equal(t, want, got)
	}
	for _, value := range []string{"true", "usr-0", first.String() + ",", "grn:acme/iam/user/usr-0", "grn:root/iam/org/acme", "grn:root/iam/user/*"} {
		t.Setenv(string(envStaffReaders), value)
		_, err := staffReaders()
		require.ErrorContains(t, err, "GARAM_STAFF_READERS is the GRNs of accounts", value)
		assert.NotContains(t, err.Error(), value, "what was set is not said")
	}
}

// countedRows are a store's rows in plaintext, by table.
type countedRows struct {
	rows, words map[string]int64
	err         error
}

func (c countedRows) Unsealed(context.Context) (map[string]int64, error)   { return c.rows, c.err }
func (c countedRows) PlainWords(context.Context) (map[string]int64, error) { return c.words, c.err }

func TestAllSealed_RefusesAnyRowInPlaintext(t *testing.T) {
	sealed := countedRows{rows: map[string]int64{"tasks": 0}, words: map[string]int64{"bots": 0}}
	for why, c := range map[string]struct {
		rows  countedRows
		seals bool
		says  string
	}{
		"all is sealed":           {sealed, true, ""},
		"new words are plaintext": {sealed, false, "GARAM_STAFF_READERS needs GARAM_SEAL_WORDS true"},
		"a row is left":           {countedRows{rows: map[string]int64{"tasks": 0, "emails": 2}, words: map[string]int64{}}, true, "in plaintext in emails"},
		"a word is left":          {countedRows{rows: map[string]int64{"emails": 1}, words: map[string]int64{"bots": 1}}, true, "in plaintext in bots, emails"},
	} {
		err := allSealed(t.Context(), c.rows, c.seals)
		if c.says == "" {
			assert.NoError(t, err, why)
			continue
		}
		require.ErrorContains(t, err, c.says, why)
		assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), why)
	}
	gone := errors.New("the database is gone")
	assert.ErrorIs(t, allSealed(t.Context(), countedRows{err: gone}, true), gone)
}

// Without staff nothing is set up for them, and no row is read for it.
func TestServeStaff_IsNothingWithoutStaff(t *testing.T) {
	closes, err := serveStaff(t.Context(), nil, nil, nil, nil, nil, nil, coworkFiles{})
	require.NoError(t, err)
	closes()
}

func TestCoworkUnseal_IsRefusedWhileThereAreStaff(t *testing.T) {
	t.Setenv(string(envStaffReaders), "grn:root/iam/user/usr-0")
	for _, args := range [][]string{{"cowork", "unseal"}, {"cowork", "unseal", "--messages"}, {"cowork", "unseal", "--words"}} {
		root := NewRootCommand()
		root.SetArgs(args)
		err := root.Execute()
		require.ErrorContains(t, err, "nothing is written in plaintext while GARAM_STAFF_READERS is set", args)
		assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), args)
	}
	t.Setenv(string(envStaffReaders), "nobody")
	ran := false
	run := refusedWithStaff(func(*cobra.Command, []string) error { ran = true; return nil })
	assert.Error(t, run(nil, nil), "a setting that cannot be read refuses too")
	assert.False(t, ran)
	t.Setenv(string(envStaffReaders), "")
	assert.NoError(t, run(nil, nil))
	assert.True(t, ran)
}
