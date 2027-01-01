package seat_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/seat"
)

// TestTasksTold_NamesAtMostAHundredTasks holds that a message stays short
// for whoever gave many tasks.
func TestTasksTold_NamesAtMostAHundredTasks(t *testing.T) {
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = fmt.Sprintf("task-%d", i)
	}
	told := (&seat.Tasks{}).Told(ids)
	assert.Contains(t, told, "stay with this seat")
	assert.True(t, strings.HasSuffix(told, "\n- task-99\nand 1 more."))
	assert.NotContains(t, told, "task-100")
}
