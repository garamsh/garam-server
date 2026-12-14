package postgres

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/document"
	"github.com/garamsh/garam/platform/internal/document/postgres/db"
	"github.com/garamsh/garam/platform/internal/pgxerr"
)

// memoryOf answers the path of the bot's own drawer in the memory,
// refusing a bot of another organization or whose identifier is no
// name.
func memoryOf(org, bot grn.GRN) (string, error) {
	if bot.Organization != org.Identifier {
		return "", document.ErrUnknownPath
	}
	if name, err := document.NodeName(bot.Identifier); err != nil || name != bot.Identifier {
		return "", document.ErrPath
	}
	return document.MemoryOf(bot.Identifier), nil
}

// ensureMemory makes the bot's own drawer where it is not yet.
func ensureMemory(ctx context.Context, q *db.Queries, org, bot grn.GRN, reach string) error {
	d, err := encode(document.DefaultDrawer())
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.EnsureMemoryDrawer(ctx, db.EnsureMemoryDrawerParams{
		OrgGrn: org.String(), Path: reach, Name: bot.Identifier, Drawer: d, BotGrn: bot.String(),
	}), "make the bot's memory drawer", nil, nil)
}

// inMemory is the path p of the bot's memory, empty for its drawer, as
// a path of the tree.
func inMemory(reach, p string) (string, error) {
	p, err := document.CleanPath(p)
	if err != nil || p == "" {
		return reach, err
	}
	return document.Join(reach, p), nil
}

// Memory implements document.MemoryStore.
func (s *Store) Memory(ctx context.Context, org, bot grn.GRN, parent, query string) ([]document.Node, error) {
	reach, err := memoryOf(org, bot)
	if err != nil {
		return nil, err
	}
	at, err := inMemory(reach, parent)
	if err != nil {
		return nil, err
	}
	if err := s.tx(ctx, org, "make the bot's memory drawer", func(q *db.Queries) error {
		return ensureMemory(ctx, q, org, bot, reach)
	}); err != nil {
		return nil, err
	}
	if query != "" {
		if query, err = document.Query(query); err != nil {
			return nil, err
		}
		return s.search(ctx, org, at, query, reach)
	}
	return s.children(ctx, org, at, "", reach)
}

// MemoryNode implements document.MemoryStore.
func (s *Store) MemoryNode(ctx context.Context, org, bot grn.GRN, id string) (document.Node, error) {
	reach, err := memoryOf(org, bot)
	if err != nil {
		return document.Node{}, err
	}
	n, err := s.node(ctx, org, id, reach)
	if err != nil {
		return document.Node{}, err
	}
	if !document.Within(n.Path, reach) {
		return document.Node{}, document.ErrUnknownNode
	}
	return n, nil
}

// Remember implements document.MemoryStore.
func (s *Store) Remember(ctx context.Context, org, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	reach, err := memoryOf(org, bot)
	if err != nil {
		return document.Node{}, err
	}
	if d.Parent, err = inMemory(reach, d.Parent); err != nil {
		return document.Node{}, err
	}
	return s.create(ctx, org, bot.String(), d, reach, func(q *db.Queries) error {
		return ensureMemory(ctx, q, org, bot, reach)
	})
}

// ChangeMemory implements document.MemoryStore.
func (s *Store) ChangeMemory(ctx context.Context, org, bot grn.GRN, id string, c document.NodeChange) (document.Node, error) {
	if _, err := s.MemoryNode(ctx, org, bot, id); err != nil {
		return document.Node{}, err
	}
	reach, _ := memoryOf(org, bot)
	return s.change(ctx, org, bot.String(), id, c, reach)
}

// Forget implements document.MemoryStore.
func (s *Store) Forget(ctx context.Context, org, bot grn.GRN, id string) error {
	reach, err := memoryOf(org, bot)
	if err != nil {
		return err
	}
	return s.tx(ctx, org, "forget a memory", func(q *db.Queries) error {
		cur, err := lock(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		if !document.Within(cur.Path, reach) {
			return document.ErrUnknownNode
		}
		if cur.Path == reach {
			return document.ErrReserved
		}
		_, err = q.DeleteSubtree(ctx, db.DeleteSubtreeParams{OrgGrn: org.String(), Path: cur.Path})
		return pgxerr.Classify(err, "forget a memory", nil, nil)
	})
}

// Backlinks implements document.NodeStore.
func (s *Store) Backlinks(ctx context.Context, org grn.GRN, id string) ([]document.Node, error) {
	if _, err := s.Node(ctx, org, id); err != nil {
		return nil, err
	}
	rows, err := s.q.ListNodeBacklinks(ctx, db.ListNodeBacklinksParams{
		OrgGrn: org.String(), Target: document.LinkTarget(id), Max: document.ChildrenPerPage,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list backlinks", nil, nil)
	}
	out := make([]document.Node, 0, len(rows))
	for _, r := range rows {
		n, err := nodeFromRow(db.GetNodeRow(r))
		if err != nil {
			return nil, err
		}
		if n.ID != id {
			out = append(out, n)
		}
	}
	return out, nil
}

// TakeWakes implements document.NodeStore.
func (s *Store) TakeWakes(ctx context.Context, max int) ([]document.PlannedWake, error) {
	rows, err := s.q.TakeDueWakes(ctx, int32(max))
	if err != nil {
		return nil, pgxerr.Classify(err, "take due wakes", nil, nil)
	}
	out := make([]document.PlannedWake, 0, len(rows))
	for _, r := range rows {
		org, err := grn.Parse(r.OrgGrn)
		if err != nil {
			continue
		}
		out = append(out, document.PlannedWake{Org: org, Node: uuidString(r.NodeID), Who: r.Who, At: r.At.Time})
	}
	return out, nil
}
