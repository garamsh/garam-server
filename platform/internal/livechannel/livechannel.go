// Package livechannel is garam-server's end of the live channel a
// cluster's connector dials (garam root ADR-0338, interface 4
// v1alpha2): the Hub that `serve machine` keeps each record's open
// channel in, the relay it serves those channels to `serve api` on,
// and the Calls `serve api` sends a workspace call through (ADR-0347).
// A call's content is neither read nor logged (v1alpha2 CH-10).
package livechannel

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
)

// ReasonNotConnected is the reason of ErrNotConnected.
const ReasonNotConnected = "bot_not_connected"

// ErrNotConnected answers a call for a record that holds no live
// channel now: none was opened, it ended, or the replica that held it
// is gone. The connector opens one again by itself.
var ErrNotConnected = errorx.NewWithReason(errorx.KindUnavailable, errorx.Reason{Code: ReasonNotConnected},
	"the bot's cluster holds no live channel now")

// Holders records which replica of `serve machine` holds each record's
// channel, by the relay address `serve api` reaches it on.
type Holders interface {
	// Hold records relay as the holder of record's channel, replacing
	// any holder before.
	Hold(ctx context.Context, record, relay string) error
	// Release forgets relay as the holder of record's channel, and
	// leaves a newer holder in place.
	Release(ctx context.Context, record, relay string) error
	// Holder answers the relay address holding record's channel, and
	// false where none does.
	Holder(ctx context.Context, record string) (string, bool, error)
}

// headerRecord is the relay's own header: the record whose channel a
// call goes on, and, on a 421, the record the relay holds no channel
// of. It does not travel the channel.
const headerRecord = "Garam-Live-Record"
