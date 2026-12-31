package memory_test

import (
	"testing"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/tests/blobstore"
)

func TestStore(t *testing.T) {
	blobstore.Run(t, memory.New())
}
