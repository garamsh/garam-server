package api

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/errorx"
)

// TestEndOf_SaysWhatFollowsFromEachAnswer holds that an answer the table
// does not know is one to look at later, and that only one that the task
// may not go there is a refusal.
func TestEndOf_SaysWhatFollowsFromEachAnswer(t *testing.T) {
	for ends, errs := range map[taskEnd][]error{
		taskPassed: {nil, document.ErrUnknownNode, document.ErrTrashed},
		taskAnew:   {document.ErrTaskMoved, document.ErrConflict, document.ErrGrant},
		taskRefused: {
			document.ErrTaskOrg, document.ErrTaskUnshared, document.ErrRecipient, document.ErrNotShareable,
			document.ErrOutsideList([]string{"grn:garam:iam:user:bob"}), document.ErrReserved,
			errorx.New(errorx.KindPermissionDenied, "no"),
		},
		taskLater: {
			document.ErrFull, document.ErrPageFull, document.ErrShares, document.ErrRoom,
			errorx.New(errorx.KindDataLoss, "it does not open"), errorx.New(errorx.KindInvalidArgument, "anything"),
			errorx.New(errorx.KindUnavailable, "no answer"),
		},
	} {
		for _, err := range errs {
			assert.Equal(t, ends, endOf(err), "%v", err)
			if err != nil {
				assert.Equal(t, ends, endOf(errorx.Wrap(err, "move a task")), "wrapped: %v", err)
			}
		}
	}
}
