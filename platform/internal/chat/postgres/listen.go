package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/grn"
)

// ArrivalsListening is the channel on which a turn that may be ready
// announces its bot, from any process, waking the polls arrivals holds on
// it. What was announced while nothing listened has every poll read
// again.
func ArrivalsListening(arrivals *bot.Wakes) pglisten.Channel {
	return pglisten.Channel{
		// The name queries.sql announces on.
		Name:      "garam_bot_chat_turns",
		Connected: arrivals.WakeAll,
		Notified: func(_ context.Context, payload string) error {
			of, err := grn.Parse(payload)
			if err != nil {
				return err
			}
			arrivals.Wake(of)
			return nil
		},
	}
}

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
