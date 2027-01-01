package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/connection/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// Holds implements connection.Store.
func (s *Store) Holds(ctx context.Context, org, bot grn.GRN) (bool, error) {
	held, err := db.New(s.pool).OrgHoldsBot(ctx, db.OrgHoldsBotParams{BotGrn: bot.String(), OrgGrn: org.String()})
	return held, pgxerr.Classify(err, "read a bot of the organization", nil, nil)
}

// BotConnections implements connection.Store.
func (s *Store) BotConnections(ctx context.Context, org, bot grn.GRN) ([]connection.BotConnection, error) {
	return botConnections(ctx, db.New(s.pool), org, bot)
}

func botConnections(ctx context.Context, q *db.Queries, org, bot grn.GRN) ([]connection.BotConnection, error) {
	rows, err := q.ListBotConnections(ctx, db.ListBotConnectionsParams{OrgGrn: org.String(), BotGrn: bot.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, "list a bot's connections", nil, nil)
	}
	out := make([]connection.BotConnection, len(rows))
	for i, r := range rows {
		out[i] = connection.BotConnection{Name: r.Name, Provider: r.Provider, Status: connection.Status(r.Status),
			Account: r.Account.String, Called: r.Called, Value: connection.Value(r.Value.String)}
	}
	return out, nil
}

// GivenBots implements connection.Store.
func (s *Store) GivenBots(ctx context.Context, org grn.GRN) (map[string][]connection.GivenBot, error) {
	rows, err := db.New(s.pool).ListGivenBots(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list the bots given a connection", nil, nil)
	}
	out := map[string][]connection.GivenBot{}
	for _, r := range rows {
		bot, err := grn.Parse(r.BotGrn)
		if err != nil {
			return nil, err
		}
		out[r.Name] = append(out[r.Name], connection.GivenBot{Bot: bot, Value: connection.Value(r.Value)})
	}
	return out, nil
}

// Given implements connection.Store.
func (s *Store) Given(ctx context.Context, org grn.GRN, name string, bot grn.GRN) (bool, error) {
	given, err := db.New(s.pool).IsBotGiven(ctx, db.IsBotGivenParams{OrgGrn: org.String(), Name: name, BotGrn: bot.String()})
	return given, pgxerr.Classify(err, "read whether a bot has a connection", nil, nil)
}

// ValueOf implements connection.Store.
func (s *Store) ValueOf(ctx context.Context, org grn.GRN, name string, bot grn.GRN) (connection.Value, error) {
	value, err := db.New(s.pool).BotValue(ctx, db.BotValueParams{OrgGrn: org.String(), Name: name, BotGrn: bot.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return connection.Value(value), pgxerr.Classify(err, "read a bot's value of a connection", nil, nil)
}

// Give implements connection.Store: the list is read under the
// connection's lock, which a change of the list takes too, and the bot's
// other connections under the bot's.
func (s *Store) Give(ctx context.Context, g connection.Giving) (connection.BotConnection, error) {
	var out connection.BotConnection
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.LockBotConnections(ctx, g.Bot.String()); err != nil {
			return err
		}
		if _, err := q.LockConnection(ctx, db.LockConnectionParams{OrgGrn: g.Org.String(), Name: g.Name}); err != nil {
			return pgxerr.Classify(err, "lock connection", connection.ErrNotFound, nil)
		}
		had, err := botConnections(ctx, q, g.Org, g.Bot)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(had, func(c connection.BotConnection) bool { return c.Name == g.Name })
		if at < 0 {
			return connection.ErrNotOnList
		}
		for _, other := range had {
			if other.Name != g.Name && other.Value != "" && slices.Contains(g.SameServiceAs, other.Provider) {
				return connection.ErrSameService
			}
		}
		if err := q.PutBotConnection(ctx, db.PutBotConnectionParams{OrgGrn: g.Org.String(), Name: g.Name,
			BotGrn: g.Bot.String(), Value: string(g.Value), SetBy: text(g.By.String())}); err != nil {
			return err
		}
		out = had[at]
		out.Value = g.Value
		return nil
	})
	if errors.Is(err, connection.ErrNotFound) || errors.Is(err, connection.ErrNotOnList) || errors.Is(err, connection.ErrSameService) {
		return connection.BotConnection{}, err
	}
	return out, pgxerr.Classify(err, "give a bot a connection", nil, nil)
}

// TakeFrom implements connection.Store.
func (s *Store) TakeFrom(ctx context.Context, org grn.GRN, name string, bot grn.GRN) error {
	err := db.New(s.pool).DeleteBotConnection(ctx, db.DeleteBotConnectionParams{OrgGrn: org.String(), Name: name, BotGrn: bot.String()})
	return pgxerr.Classify(err, "take a connection from a bot", nil, nil)
}
