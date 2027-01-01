package api

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/task"
)

// An owner's answer lets a bot tell of no page but those they were found
// to read.
func TestLetTaskPages_APageNotAmongThoseRead(t *testing.T) {
	s := &Server{}
	q := task.ErrandQuestion{Pages: []task.ErrandPage{{Page: "11111111-1111-1111-1111-111111111111"}}}
	for name, may := range map[string][]task.ErrandPage{
		"none":                   nil,
		"the task's own entry":   {{Page: q.Pages[0].Page, Task: true}},
		"another page than this": {{Page: "22222222-2222-2222-2222-222222222222"}},
	} {
		err := s.letTaskPages(task.OwnErrand{}, may)(t.Context(), nil, q)
		assert.ErrorIs(t, err, document.ErrErrandReadMore, name)
	}
}
