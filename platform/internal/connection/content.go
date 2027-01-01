package connection

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// Read is a connection whose service answered a call, and the provider it
// was of then.
type Read struct {
	Connection, Provider string
}

// ContentSource is a connection whose content was read and whose service
// asks to be named.
type ContentSource struct {
	Connection  string
	Attribution Attribution
}

// ContentFrom answers, for each of ids, the services to name: those whose
// content was read in it or in an earlier one of its conversation. An id
// is a call, a run, a chat turn or a message of a chat. One that read
// none has no entry.
func (s *Service) ContentFrom(ctx context.Context, org grn.GRN,
	ids ...uuid.UUID) (map[uuid.UUID][]ContentSource, error) {
	var named []string
	for _, p := range s.providers {
		if p.Attribution != nil {
			named = append(named, p.ID)
		}
	}
	// No deployment pays for the reading that names no service.
	if len(named) == 0 || len(ids) == 0 {
		return nil, nil
	}
	read, err := s.store.ContentRead(ctx, org, ids, named)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]ContentSource{}
	for id, connections := range read {
		for _, r := range connections {
			if slices.ContainsFunc(out[id], func(had ContentSource) bool { return had.Connection == r.Connection }) {
				continue
			}
			out[id] = append(out[id], ContentSource{Connection: r.Connection,
				Attribution: *s.Provider(r.Provider).Attribution})
		}
	}
	return out, nil
}
