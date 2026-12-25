package seat_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/grn"
)

// TestTasksTold_SaysWhyAndNamesAtMostAHundredPages holds what a message
// says of a seat that was filled and of one that was deleted, and that it
// stays short for whoever gave many tasks.
func TestTasksTold_SaysWhyAndNamesAtMostAHundredPages(t *testing.T) {
	filled := seat.Tasks{To: grn.New("acme", "bot", "reg-1")}
	assert.Contains(t, filled.Told([]string{"a", "b"}), "stay with this seat")
	assert.True(t, strings.HasSuffix(filled.Told([]string{"a", "b"}), ":\n- a\n- b"))

	pages := make([]string, 101)
	for i := range pages {
		pages[i] = fmt.Sprintf("page-%d", i)
	}
	told := (&seat.Tasks{}).Told(pages)
	assert.Contains(t, told, "with nobody now")
	assert.True(t, strings.HasSuffix(told, "\n- page-99\nand 1 more."))
	assert.NotContains(t, told, "page-100")
}
