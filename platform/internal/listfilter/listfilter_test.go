package listfilter_test

import (
	"encoding/base64"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
)

func ptr[T any](v T) *T { return &v }

// TestParsePage_BoundsTheSize keeps a caller from reading a list whole:
// nothing, zero and anything past the bound are the bound, and only a
// negative size is refused.
func TestParsePage_BoundsTheSize(t *testing.T) {
	tests := []struct {
		name    string
		size    *int32
		want    int
		refuses bool
	}{
		{name: "absent is the bound", want: 50},
		{name: "zero is the bound", size: ptr[int32](0), want: 50},
		{name: "below the bound", size: ptr[int32](7), want: 7},
		{name: "the bound itself", size: ptr[int32](50), want: 50},
		{name: "past the bound is the bound", size: ptr[int32](math.MaxInt32), want: 50},
		{name: "negative", size: ptr[int32](-1), refuses: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := listfilter.ParsePage(tt.size, nil, 50)

			if tt.refuses {
				require.Error(t, err)
				assert.True(t, errorx.IsKind(err, errorx.KindOutOfRange), "the kind wire.StatusOf maps to 400")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, listfilter.Page{Size: tt.want}, got)
		})
	}
}

// TestParsePage_ReadsBackTheTokenAPageAnswered round-trips a cursor and
// refuses what no page answered, as the 400 a list owes it.
func TestParsePage_ReadsBackTheTokenAPageAnswered(t *testing.T) {
	at := time.Date(2026, 12, 16, 9, 30, 0, 123456000, time.UTC)
	c := listfilter.At(at, "42")

	got, err := listfilter.ParsePage(nil, ptr(c.Token()), 10)

	require.NoError(t, err)
	assert.Equal(t, listfilter.Page{Size: 10, After: c}, got)
	back, err := got.After.Time()
	require.NoError(t, err)
	assert.True(t, at.Equal(back))

	for name, token := range map[string]string{
		"not base64":       "%%%",
		"not the pair":     base64.RawURLEncoding.EncodeToString([]byte(`{"a":1}`)),
		"no id":            base64.RawURLEncoding.EncodeToString([]byte(`["k",""]`)),
		"a forged garbage": "AAAA",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := listfilter.ParsePage(nil, ptr(token), 10)

			require.ErrorIs(t, err, listfilter.ErrToken)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
			assert.NotContains(t, err.Error(), token)
		})
	}
}

// TestCursorTime_RefusesAKeyThatIsNoTime is the store's half of the
// 400: a token that decodes but holds no time is still not one a
// time-ordered list answered.
func TestCursorTime_RefusesAKeyThatIsNoTime(t *testing.T) {
	_, err := listfilter.Cursor{Key: "grn:x", ID: "1"}.Time()

	require.ErrorIs(t, err, listfilter.ErrToken)
}

// TestCut_AnswersATokenOnlyWhenAnotherPageFollows reads the extra entry
// Filter asks for as the sign of a next page, and names the last entry
// kept, never the extra one.
func TestCut_AnswersATokenOnlyWhenAnotherPageFollows(t *testing.T) {
	p := listfilter.Page{Size: 2}
	id := func(s string) listfilter.Cursor { return listfilter.Cursor{ID: s} }

	assert.Equal(t, listfilter.Filter{Limit: 3}, p.Filter())

	rows, next := listfilter.Cut([]string{"a", "b"}, p, id)
	assert.Equal(t, []string{"a", "b"}, rows)
	assert.Nil(t, next, "a page that holds no more than its size is the last")

	rows, next = listfilter.Cut([]string{"a", "b", "c"}, p, id)
	assert.Equal(t, []string{"a", "b"}, rows)
	require.NotNil(t, next)
	again, err := listfilter.ParsePage(nil, next, 2)
	require.NoError(t, err)
	assert.Equal(t, id("b"), again.After)
}

// TestParseNeedle_IsTrimmedAndBounded counts the bound in characters,
// not bytes: a hundred two-byte characters are accepted, which a
// byte count would refuse. The accepted rows are the control.
func TestParseNeedle_IsTrimmedAndBounded(t *testing.T) {
	tests := []struct {
		name, q, want string
		refuses       bool
	}{
		{name: "an ordinary needle", q: "ops", want: "ops"},
		{name: "trimmed", q: "  ops \t", want: "ops"},
		{name: "a hundred characters", q: strings.Repeat("가", 100), want: strings.Repeat("가", 100)},
		{name: "empty", q: "", refuses: true},
		{name: "blank", q: " \t ", refuses: true},
		{name: "a hundred and one characters", q: strings.Repeat("a", 101), refuses: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := listfilter.ParseNeedle(tt.q)

			if !tt.refuses {
				require.NoError(t, err)
				assert.Equal(t, tt.want, got.Text())
				return
			}
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "the kind wire.StatusOf maps to 400")
		})
	}
}
