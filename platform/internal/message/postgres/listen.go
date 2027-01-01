package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/grn"
)

// Listening is the channel on which a message that may be ready announces
// its recipient, from any process, waking wakes' claims on it. What was
// announced while nothing listened has every claim read again.
func Listening(wakes *bot.Wakes) pglisten.Channel {
	return pglisten.Channel{
		// The name queries.sql announces on.
		Name:      "garam_messages",
		Connected: wakes.WakeAll,
		Notified: func(_ context.Context, payload string) error {
			recipient, err := grn.Parse(payload)
			if err != nil {
				return err
			}
			wakes.Wake(recipient)
			return nil
		},
	}
}
