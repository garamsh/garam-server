package agentemail_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

func TestThreadPage_LeadsOnFromTheLinesGoneThrough(t *testing.T) {
	start := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	line := func(minute int, size int64) agentemail.ThreadLine {
		return agentemail.ThreadLine{At: start.Add(time.Duration(minute) * time.Minute), ID: uuid.New(), Size: size}
	}
	small := []agentemail.ThreadLine{line(0, 1), line(1, 1), line(2, 1)}
	large := []agentemail.ThreadLine{line(0, agentemail.ThreadPageBytes), line(1, 1), line(2, 1)}
	after := func(l agentemail.ThreadLine) *listfilter.Cursor {
		c := listfilter.At(l.At, l.ID.String())
		return &c
	}
	for name, c := range map[string]struct {
		lines []agentemail.ThreadLine
		gone  map[int]bool
		read  int
		next  *listfilter.Cursor
	}{
		"more than a page":                {lines: small, read: 2, next: after(small[1])},
		"the last of a page went":         {lines: small, gone: map[int]bool{1: true}, read: 1, next: after(small[1])},
		"a whole page went":               {lines: small, gone: map[int]bool{0: true, 1: true}, next: after(small[1])},
		"all that there is":               {lines: small[:2], read: 2},
		"short for its size":              {lines: large, read: 1, next: after(large[0])},
		"one large email that went stops": {lines: large, gone: map[int]bool{0: true}, read: 1, next: after(large[1])},
	} {
		t.Run(name, func(t *testing.T) {
			messages, next, err := agentemail.ThreadPage(c.lines, 2, func(i int) (agentemail.Message, bool, error) {
				return agentemail.Message{ID: c.lines[i].ID}, !c.gone[i], nil
			})

			require.NoError(t, err)
			assert.Len(t, messages, c.read)
			assert.Equal(t, c.next, next)
		})
	}
}
