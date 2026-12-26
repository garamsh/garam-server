package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
)

// TurnsListening is the channel a write of a turn's stop or watch, and
// its deletion, are announced on, waking the requests held on it.
func TurnsListening(wakes *chat.TurnWakes) pglisten.Channel {
	return pglisten.Channel{
		// The name the triggers of migration 000225 announce on.
		Name:      "garam_chat_turn",
		Connected: wakes.WakeAll,
		Notified: func(_ context.Context, turn string) error {
			wakes.Wake(turn)
			return nil
		},
	}
}
