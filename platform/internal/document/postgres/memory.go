package postgres

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// homePosition is where a bot's home page goes among the others: the
// order of the homes is not one anybody reads.
const homePosition = "i"

// home answers the ID of the bot's home page under the bots' memory,
// made where it is not yet, and refuses a bot of another organization
// or whose identifier a title does not take.
func home(ctx context.Context, q *queries, org, bot grn.GRN) (string, error) {
	if bot.Organization != org.Identifier {
		return "", document.ErrUnknownNode
	}
	if title, err := document.Title(bot.Identifier); err != nil || title != bot.Identifier || title == "" {
		return "", cowork.ErrTitle
	}
	memory, err := memoryPage(ctx, q, org)
	if err != nil {
		return "", err
	}
	of := db.BotHomeParams{OrgGrn: org.String(), Memory: memory, BotGrn: bot.String()}
	id, err := q.BotHome(ctx, of)
	if errors.Is(err, pgx.ErrNoRows) {
		// Its title is sealed and names nobody to the database, so two
		// calls that make one home take turns at the page it is under.
		if _, err := q.LockMemoryPage(ctx, org.String()); err != nil {
			return "", pgxerr.Classify(err, "make the bot's home page", document.ErrUnknownNode, nil)
		}
		if id, err = q.BotHome(ctx, of); errors.Is(err, pgx.ErrNoRows) {
			return makeHome(ctx, q, org, bot, memory)
		}
	}
	if err != nil {
		return "", pgxerr.Classify(err, "read the bot's home page", nil, nil)
	}
	return uuidString(id), nil
}

func makeHome(ctx context.Context, q *queries, org, bot grn.GRN, memory pgtype.UUID) (string, error) {
	id := newID()
	if _, err := q.insertNode(ctx, org, id, memory, document.Node{
		Title: bot.Identifier, Kind: document.NodePage, Position: homePosition, Author: bot.String(),
	}); err != nil {
		return "", err
	}
	_, err := refreshSize(ctx, q, id)
	return uuidString(id), err
}

// MemoryOf implements document.MemoryStore. A bot's home page is right
// under the memory page and named by the bot's identifier.
func (s *Store) MemoryOf(ctx context.Context, org grn.GRN, id string) (bot, home string, err error) {
	pid, err := nodeID(id)
	if err != nil {
		return "", "", err
	}
	q := s.reads()
	n, err := readHeld(ctx, q, org, pid)
	if err != nil {
		return "", "", err
	}
	up, err := ancestors(ctx, q, org, pid)
	if err != nil {
		return "", "", err
	}
	for i, a := range up {
		if a.Reserved.String != string(document.ReservedMemory) {
			continue
		}
		if i == 0 {
			return n.Title, n.ID, nil
		}
		at := up[i-1]
		bot, err = q.nodeTitle(ctx, org, at.ID, at.KeyVersion, at.Title, at.TitleSealed)
		return bot, uuidString(at.ID), err
	}
	return "", "", nil
}

// Home implements document.MemoryStore.
func (s *Store) Home(ctx context.Context, org, bot grn.GRN) (string, error) {
	var id string
	err := s.tx(ctx, org, "make the bot's home page", func(q *queries) error {
		var err error
		id, err = home(ctx, q, org, bot)
		return err
	})
	return id, err
}

// Memory implements document.MemoryStore.
func (s *Store) Memory(ctx context.Context, org, bot grn.GRN, parent string) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "list the bot's memory", func(q *queries) error {
		reach, err := home(ctx, q, org, bot)
		if err != nil {
			return err
		}
		if parent == "" {
			parent = reach
		}
		p, err := lock(ctx, q, org, parent, reach)
		if err != nil {
			return err
		}
		pid, _ := nodeID(p.ID)
		rows, err := q.ListPageChildren(ctx, db.ListPageChildrenParams{
			OrgGrn: org.String(), Parent: pid, AfterID: zeroID, Max: document.ChildrenPerPage,
		})
		if err != nil {
			return pgxerr.Classify(err, "list the bot's memory", nil, nil)
		}
		out, err = openNodes(ctx, q, org, rows, func(r db.ListPageChildrenRow) db.GetNodeRow { return db.GetNodeRow(r) })
		return err
	})
	return out, err
}

// SearchMemory implements document.MemoryStore.
func (s *Store) SearchMemory(ctx context.Context, org, bot grn.GRN, query string) ([]document.Node, error) {
	var out []document.Node
	err := s.tx(ctx, org, "search the bot's memory", func(q *queries) error {
		out = nil
		reach, err := home(ctx, q, org, bot)
		if err != nil {
			return err
		}
		rows, err := q.ListMemoryPages(ctx, db.ListMemoryPagesParams{OrgGrn: org.String(), Home: mustID(reach), Max: document.TreeNodes})
		if err != nil {
			return pgxerr.Classify(err, "search the bot's memory", nil, nil)
		}
		pages, err := openNodes(ctx, q, org, rows, func(r db.ListMemoryPagesRow) db.GetNodeRow { return db.GetNodeRow(r) })
		if err != nil {
			return err
		}
		for _, n := range pages {
			if document.Matches(n, strings.TrimSpace(query)) {
				out = append(out, n)
				if len(out) == document.SearchResults {
					break
				}
			}
		}
		return nil
	})
	return out, err
}

// MemoryNode implements document.MemoryStore.
func (s *Store) MemoryNode(ctx context.Context, org, bot grn.GRN, id string) (document.Node, error) {
	var n document.Node
	err := s.tx(ctx, org, "read the bot's memory", func(q *queries) error {
		reach, err := home(ctx, q, org, bot)
		if err != nil {
			return err
		}
		if n, err = lock(ctx, q, org, id, reach); err != nil {
			return err
		}
		if n.TrashedAt != nil {
			return document.ErrUnknownNode
		}
		return nil
	})
	return n, err
}

// Remember implements document.MemoryStore.
func (s *Store) Remember(ctx context.Context, org, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	var made document.Node
	err := s.tx(ctx, org, "remember", func(q *queries) error {
		reach, err := home(ctx, q, org, bot)
		if err != nil {
			return err
		}
		if d.Parent == "" {
			d.Parent = reach
		}
		made, err = s.create(ctx, q, org, bot.String(), d, reach, nil)
		return err
	})
	return made, err
}

// ChangeMemory implements document.MemoryStore.
func (s *Store) ChangeMemory(ctx context.Context, org, bot grn.GRN, id string, c document.NodeChange) (document.Node, error) {
	var next document.Node
	err := s.tx(ctx, org, "change a memory", func(q *queries) error {
		reach, err := home(ctx, q, org, bot)
		if err != nil {
			return err
		}
		cur, err := lock(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		if cur.ID == reach {
			return document.ErrReserved
		}
		next, err = s.changeHeld(ctx, q, org, bot.String(), cur, c)
		return err
	})
	return next, err
}

// Forget implements document.MemoryStore.
func (s *Store) Forget(ctx context.Context, org, bot grn.GRN, id string) error {
	return s.tx(ctx, org, "forget a memory", func(q *queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		reach, err := home(ctx, q, org, bot)
		if err != nil {
			return err
		}
		cur, err := lock(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		if cur.ID == reach {
			return document.ErrReserved
		}
		pid, _ := nodeID(cur.ID)
		if _, err := q.LockNodeToDelete(ctx, db.LockNodeToDeleteParams{OrgGrn: org.String(), ID: pid}); err != nil {
			return pgxerr.Classify(err, "lock page", document.ErrUnknownNode, nil)
		}
		_, err = q.DeleteNode(ctx, db.DeleteNodeParams{OrgGrn: org.String(), ID: pid})
		return pgxerr.Classify(err, "forget a memory", nil, nil)
	})
}

// TakeWakes implements document.NodeStore. A wake is deleted once it is
// opened. One whose space key does not open, for whatever reason,
// stays for the next call, and this one goes past every wake under that
// key: the settings may name the wrong root key, and the wakes are good
// once they are right. One whose key opens and that does not itself
// will never open, and is dropped.
func (s *Store) TakeWakes(ctx context.Context, max int) ([]document.PlannedWake, error) {
	var out []document.PlannedWake
	// The keys that do not open are kept across the runs of the
	// transaction, so each run goes on from the last.
	var orgs []string
	var versions []int32
	past := map[keyNeed]bool{}
	err := s.plain(ctx, "take due wakes", func(q *queries) error {
		out = nil
		for len(out) < max {
			rows, err := q.LockDueWakes(ctx, db.LockDueWakesParams{PastOrgs: orgs, PastVersions: versions, Max: int32(max - len(out))})
			if err != nil {
				return pgxerr.Classify(err, "take due wakes", nil, nil)
			}
			met := len(past)
			taken := make([]pgtype.UUID, 0, len(rows))
			for _, r := range rows {
				org, err := grn.Parse(r.OrgGrn)
				if err != nil {
					taken = append(taken, r.ID)
					continue
				}
				under := keyNeed{owner: ofOrg(org), version: r.KeyVersion}
				if past[under] {
					continue
				}
				if r.KeyVersion != 0 {
					_, err := q.spaceKey(ctx, under.owner, r.KeyVersion)
					if errors.Is(err, errNotFetched) {
						continue
					}
					if err != nil {
						slog.ErrorContext(ctx, "the meetings' wakes go past an owner", slog.String("owner", r.OrgGrn),
							slog.String("kind", errorx.KindOf(err).String()), slog.String("error", err.Error()))
						past[under] = true
						orgs, versions = append(orgs, r.OrgGrn), append(versions, r.KeyVersion)
						continue
					}
				}
				who, err := q.wakeWho(ctx, org, r)
				if err != nil && !errorx.IsKind(err, errorx.KindDataLoss) {
					return err
				}
				taken = append(taken, r.ID)
				if err != nil {
					slog.ErrorContext(ctx, "a meeting's wake does not open and is dropped",
						slog.String("node", uuidString(r.NodeID)), slog.String("error", err.Error()))
					continue
				}
				out = append(out, document.PlannedWake{Org: org, Node: uuidString(r.NodeID), Who: who, At: r.At.Time})
			}
			if len(q.missing) > 0 {
				return errNotFetched
			}
			if err := q.DeleteWakes(ctx, taken); err != nil {
				return pgxerr.Classify(err, "take due wakes", nil, nil)
			}
			if len(past) == met {
				return nil
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
