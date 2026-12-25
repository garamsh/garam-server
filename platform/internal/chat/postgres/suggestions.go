package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/errorx"
)

// SuggestionChannel is the LISTEN/NOTIFY channel a suggestion travels
// on: no row, and nothing kept for a process that is not listening
// (ADR-0423). The payload is the person's own words to be, so no error
// here carries it.
const SuggestionChannel = "garam_chat_suggestion"

// Suggestions carries suggestions between garam's processes.
type Suggestions struct {
	pool *pgxpool.Pool
}

var _ chat.Announcer = (*Suggestions)(nil)

// NewSuggestions constructs a Suggestions over pool.
func NewSuggestions(pool *pgxpool.Pool) *Suggestions {
	return &Suggestions{pool: pool}
}

// Announce implements chat.Announcer.
func (s *Suggestions) Announce(ctx context.Context, suggestion chat.Suggestion) error {
	payload, err := json.Marshal(suggestion)
	if err != nil {
		return errorx.New(errorx.KindInternal, "chat suggestion: encode")
	}
	if _, err := s.pool.Exec(ctx, "SELECT pg_notify($1, $2)", SuggestionChannel, string(payload)); err != nil {
		return errorx.Wrap(err, "chat suggestion: announce", errorx.KindUnavailable)
	}
	return nil
}

// Listening is the channel hold is told of announced suggestions from.
func (s *Suggestions) Listening(hold func(chat.Suggestion)) pglisten.Channel {
	return pglisten.Channel{
		Name: SuggestionChannel,
		Notified: func(_ context.Context, payload string) error {
			var suggestion chat.Suggestion
			if err := json.Unmarshal([]byte(payload), &suggestion); err != nil {
				return errorx.New(errorx.KindInternal, "chat suggestion: payload")
			}
			hold(suggestion)
			return nil
		},
	}
}
