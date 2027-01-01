package memory_test

import (
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/agentemail/source/memory"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source/sourcetest"
)

func TestSource_KeepsTheContract(t *testing.T) {
	sourcetest.Run(t, func(*testing.T) sourcetest.Harness {
		now := time.Now()
		s := memory.New(func() time.Time { return now })
		return sourcetest.Harness{Source: s, Deliver: s.Deliver, Elapse: func() { now = now.Add(memory.Hidden) },
			Pass: func(d time.Duration) { now = now.Add(d) }}
	})
}
