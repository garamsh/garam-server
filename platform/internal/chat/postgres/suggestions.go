package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/errorx"
)

// SuggestionChannel is the LISTEN/NOTIFY channel a suggestion travels
// on: no row, and nothing kept for a process that is not listening
// (ADR-0423). The payload is the person's own words to be, so it travels
// sealed and no error here carries it.
const SuggestionChannel = "garam_chat_suggestion"

// Suggestions carries suggestions between garam's processes.
type Suggestions struct {
	pool   *pgxpool.Pool
	sealer ca.Sealer
}

var _ chat.Announcer = (*Suggestions)(nil)

// NewSuggestions constructs a Suggestions over pool, sealing under
// sealer, whose key every process that announces or listens must share.
func NewSuggestions(pool *pgxpool.Pool, sealer ca.Sealer) *Suggestions {
	return &Suggestions{pool: pool, sealer: sealer}
}

// Announce implements chat.Announcer.
func (s *Suggestions) Announce(ctx context.Context, suggestion chat.Suggestion) error {
	payload, err := json.Marshal(suggestion)
	if err != nil {
		return errorx.New(errorx.KindInternal, "chat suggestion: encode")
	}
	sealed, err := s.sealer.Seal(ctx, []byte(SuggestionChannel), payload)
	if err != nil {
		return errorx.New(errorx.KindInternal, "chat suggestion: seal")
	}
	if _, err := s.pool.Exec(ctx, "SELECT pg_notify($1, $2)", SuggestionChannel,
		base64.StdEncoding.EncodeToString(sealed)); err != nil {
		return errorx.Wrap(err, "chat suggestion: announce", errorx.KindUnavailable)
	}
	return nil
}

// Listening is the channel hold is told of announced suggestions from.
func (s *Suggestions) Listening(hold func(chat.Suggestion)) pglisten.Channel {
	return pglisten.Channel{
		Name: SuggestionChannel,
		Notified: func(ctx context.Context, payload string) error {
			// One that does not open is only dropped: a suggestion is
			// no reason to reopen the listener every channel shares.
			sealed, err := base64.StdEncoding.DecodeString(payload)
			if err != nil {
				slog.WarnContext(ctx, "chat suggestion: not sealed")
				return nil
			}
			opened, err := s.sealer.Open(ctx, []byte(SuggestionChannel), sealed)
			if err != nil {
				slog.WarnContext(ctx, "chat suggestion: does not open")
				return nil
			}
			var suggestion chat.Suggestion
			if err := json.Unmarshal(opened, &suggestion); err != nil {
				return errorx.New(errorx.KindInternal, "chat suggestion: payload")
			}
			hold(suggestion)
			return nil
		},
	}
}
