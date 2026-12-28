package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
)

type recordedOperation struct {
	id, kind string
	tables   []string
}

// RecordChanges tells the database which operation a request's writes
// are of, so that the rows of org_changes say it (ADR-0473 decision 9).
// Who is acting is added when a handler authenticates the caller.
func RecordChanges(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			// oauthCallback is the one GET that writes, and its row is
			// given the actor by the connection's store.
			next.ServeHTTP(w, r)
			return
		}
		act := orgchange.Act{}
		if op, ok := recordedOperations[r.Pattern]; ok {
			id, err := randomHex(16)
			if err != nil {
				writeError(w, err)
				return
			}
			act = orgchange.Act{Operation: op.id, Kind: op.kind, Tables: op.tables, Request: id, Changed: bodyFields(r)}
			if org := r.PathValue("org"); org != "" {
				act.Org = orgGRN(org).String()
				if id := r.PathValue("bot"); id != "" && slices.Contains(op.tables, "bot_declarations") {
					act.Item = bot.BotGRN(org, id).String()
				}
			}
		}
		next.ServeHTTP(w, r.WithContext(orgchange.With(r.Context(), act)))
	})
}

// bodyFields is the names of the fields of the JSON object r carries,
// and nothing of their values; r's body reads as it did. A body that
// is not one object names none.
func bodyFields(r *http.Request) []string {
	if r.Body == nil || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	body, err := io.ReadAll(r.Body)
	rest := r.Body
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), rest), rest}
	if err != nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(fields))
}

// WithChanges sets where a change that writes no table of the
// platform's is recorded.
func (s *Server) WithChanges(record orgchange.Record) *Server {
	s.changes = record
	return s
}

// recordChange records a change r made outside the platform's tables.
// The change stands, so a row that cannot be written fails nothing and
// is logged.
func (s *Server) recordChange(r *http.Request, org, kind, item string) {
	if s.changes == nil {
		return
	}
	if err := s.changes(context.WithoutCancel(r.Context()), org, kind, item); err != nil {
		slog.ErrorContext(r.Context(), "change not recorded", slog.String("org", org), slog.String("error", err.Error()))
	}
}
