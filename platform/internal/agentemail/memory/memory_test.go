package memory_test

import (
	"testing"

	"github.com/garamsh/garam-server/platform/internal/agentemail/memory"
	"github.com/garamsh/garam-server/platform/tests/emaildomains"
)

func TestDomains_Contract(t *testing.T) {
	emaildomains.Run(t, memory.New(), "agents.example.com")
}
