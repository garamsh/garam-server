package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/grn"
)

// attributionToAPI is what a provider asks to be shown, nil where it asks
// nothing.
func attributionToAPI(a *connection.Attribution) *apigen.Attribution {
	if a == nil {
		return nil
	}
	return &apigen.Attribution{Name: a.Name, Url: a.URL, Mark: a.Mark}
}

// contentFrom answers, for each of ids, the `contentFrom` of what it
// names: a call, a run, a chat turn or a message of a chat. One with none
// has no entry.
func (s *Server) contentFrom(ctx context.Context, org grn.GRN,
	ids []uuid.UUID) (map[uuid.UUID]*[]apigen.ContentSource, error) {
	if s.connections == nil {
		return nil, nil
	}
	read, err := s.connections.ContentFrom(ctx, org, ids...)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]*[]apigen.ContentSource, len(read))
	for id, sources := range read {
		drawn := make([]apigen.ContentSource, len(sources))
		for i, source := range sources {
			drawn[i] = apigen.ContentSource{Connection: source.Connection,
				Attribution: *attributionToAPI(&source.Attribution)}
		}
		out[id] = &drawn
	}
	return out, nil
}

// fillContentFrom sets the `contentFrom` that fields point at, each by the
// id it is read under. An id that is none reads nothing.
func (s *Server) fillContentFrom(ctx context.Context, org grn.GRN,
	fields map[string][]**[]apigen.ContentSource) error {
	ids := make([]uuid.UUID, 0, len(fields))
	for named := range fields {
		if id, err := uuid.Parse(named); err == nil {
			ids = append(ids, id)
		}
	}
	found, err := s.contentFrom(ctx, org, ids)
	if err != nil {
		return err
	}
	for id, sources := range found {
		for _, field := range fields[id.String()] {
			*field = sources
		}
	}
	return nil
}

// sourceMessages says what a bot's messages were written from. A person's
// own words are from no service.
func (s *Server) sourceMessages(ctx context.Context, org grn.GRN, messages []*apigen.ChatMessage) error {
	fields := map[string][]**[]apigen.ContentSource{}
	for _, m := range messages {
		if chat.IsBot(m.Sender) {
			fields[m.Id] = append(fields[m.Id], &m.ContentFrom)
		}
	}
	return s.fillContentFrom(ctx, org, fields)
}

// sourceCards says what cards were written from, each by the message that
// asked.
func (s *Server) sourceCards(ctx context.Context, org grn.GRN, cards []*apigen.ChatCard) error {
	fields := map[string][]**[]apigen.ContentSource{}
	for _, c := range cards {
		fields[c.Turn] = append(fields[c.Turn], &c.ContentFrom)
	}
	return s.fillContentFrom(ctx, org, fields)
}

// namedLines are the lines that what a run writes is to hold, one for each
// service to name; none for a request that is no run's.
func (s *Server) namedLines(r *http.Request, org grn.GRN) ([]string, error) {
	at := forRun(r)
	if at == nil || s.connections == nil {
		return nil, nil
	}
	run, err := uuid.Parse(at.run.ID)
	if err != nil {
		return nil, nil
	}
	read, err := s.connections.ContentFrom(r.Context(), org, run)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, source := range read[run] {
		line := "Content from " + source.Attribution.Name + " (" + source.Attribution.URL + ")"
		if !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// namedText puts into text, which a run writes, the lines it is to hold. A nil
// text is one the request does not write, and stays nil.
func (s *Server) namedText(r *http.Request, org grn.GRN, text *string) (*string, error) {
	if text == nil {
		return nil, nil
	}
	lines, err := s.namedLines(r, org)
	if err != nil || len(lines) == 0 {
		return text, err
	}
	out := document.WithLines(*text, lines)
	return &out, nil
}

// namedDraft names in a new page's body the services its run read. A draft
// with no body takes its parent's template, which is not the run's words.
func (s *Server) namedDraft(r *http.Request, org grn.GRN, d *document.NodeDraft) (err error) {
	if d.Kind != "" && d.Kind != document.NodePage {
		return nil
	}
	d.Body, err = s.namedText(r, org, d.Body)
	return err
}
