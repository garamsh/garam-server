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
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	garamapi "github.com/garamsh/garam/api"
	"github.com/garamsh/garam/lib/grn"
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
		op, recorded := recordedOperations[r.Pattern]
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !recorded {
			// oauthCallback is the one other GET that writes, and its row
			// is given the actor by the connection's store.
			next.ServeHTTP(w, r)
			return
		}
		act := orgchange.Act{}
		if recorded {
			id, err := randomHex(16)
			if err != nil {
				writeError(w, err)
				return
			}
			act = orgchange.Act{Operation: op.id, Kind: op.kind, Tables: op.tables, Request: id, Changed: bodyFields(r, op.id)}
			if u, ok := r.Context().Value(undoingKey{}).(undoing); ok {
				act.Undoes, act.Request = u.line, u.request
			}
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

// mostBody is the most of a body that is read for its fields' names.
const mostBody = 1 << 20

// bodyFields is the fields of the contract's request body for operation
// that r's JSON object carries, and nothing of their values; r's body
// reads as it did. A name the contract does not give, which is whatever
// the sender made up, is left out, and so is a body that is not one
// object.
func bodyFields(r *http.Request, operation string) []string {
	known := requestFields()[operation]
	if len(known) == 0 || r.Body == nil || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, mostBody))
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
	return slices.DeleteFunc(slices.Sorted(maps.Keys(fields)), func(name string) bool { return !known[name] })
}

// contractSchema is as much of a schema of the contract as names the
// fields of an object.
type contractSchema struct {
	Ref        string               `yaml:"$ref"`
	Properties map[string]yaml.Node `yaml:"properties"`
	AllOf      []contractSchema     `yaml:"allOf"`
	OneOf      []contractSchema     `yaml:"oneOf"`
	AnyOf      []contractSchema     `yaml:"anyOf"`
}

// requestFields is, for each operation of the contract, the fields of
// its JSON request body.
var requestFields = sync.OnceValue(func() map[string]map[string]bool {
	var spec struct {
		Paths      map[string]map[string]yaml.Node `yaml:"paths"`
		Components struct {
			Schemas       map[string]contractSchema `yaml:"schemas"`
			RequestBodies map[string]contractBody   `yaml:"requestBodies"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(garamapi.OpenAPI, &spec); err != nil {
		slog.Error("the contract's request fields are not read", slog.String("error", err.Error()))
		return nil
	}
	var add func(into map[string]bool, s contractSchema, depth int)
	add = func(into map[string]bool, s contractSchema, depth int) {
		if depth > 8 {
			return
		}
		if name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/"); ok {
			add(into, spec.Components.Schemas[name], depth+1)
		}
		for name := range s.Properties {
			into[name] = true
		}
		for _, part := range slices.Concat(s.AllOf, s.OneOf, s.AnyOf) {
			add(into, part, depth+1)
		}
	}
	out := map[string]map[string]bool{}
	for _, path := range spec.Paths {
		for _, node := range path {
			var op struct {
				OperationID string       `yaml:"operationId"`
				RequestBody contractBody `yaml:"requestBody"`
			}
			// A path's parameters stand beside its operations and are
			// none.
			if node.Decode(&op) != nil || op.OperationID == "" {
				continue
			}
			body := op.RequestBody
			if name, ok := strings.CutPrefix(body.Ref, "#/components/requestBodies/"); ok {
				body = spec.Components.RequestBodies[name]
			}
			fields := map[string]bool{}
			add(fields, body.Content["application/json"].Schema, 0)
			out[op.OperationID] = fields
		}
	}
	return out
})

type contractBody struct {
	Ref     string `yaml:"$ref"`
	Content map[string]struct {
		Schema contractSchema `yaml:"schema"`
	} `yaml:"content"`
}

// WithChanges sets where a change that writes no table of the
// platform's is recorded, and where a change's number is read.
func (s *Server) WithChanges(record orgchange.Record, numbers orgchange.Numbering) *Server {
	s.changes, s.numbers = record, numbers
	return s
}

// standingChange is [orgchange.Numbering.Standing], and none where
// changes are not recorded.
func (s *Server) standingChange(ctx context.Context, org grn.GRN) (string, error) {
	if s.numbers == nil {
		return "", nil
	}
	return s.numbers.Standing(ctx, org.String())
}

// takenChange is [orgchange.Numbering.Taken], and none where changes
// are not recorded.
func (s *Server) takenChange(ctx context.Context, org grn.GRN) (string, error) {
	if s.numbers == nil {
		return "", nil
	}
	return s.numbers.Taken(ctx, org.String())
}

// recordChange records a change r made outside the platform's tables.
// The change stands, so a row that cannot be written fails nothing and
// is logged.
func (s *Server) recordChange(r *http.Request, org, kind, item string) {
	s.writeChange(r.Context(), org, kind, item)
}

// writeChange is recordChange for the request ctx serves, and writes
// the row though the request has ended.
func (s *Server) writeChange(ctx context.Context, org, kind, item string) {
	if s.changes == nil {
		return
	}
	if err := s.changes(context.WithoutCancel(ctx), org, kind, item); err != nil {
		slog.ErrorContext(ctx, "change not recorded", slog.String("org", org), slog.String("error", err.Error()))
	}
}
