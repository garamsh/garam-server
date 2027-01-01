package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/connection/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// Answerer implements connection.Store.
func (s *Store) Answerer(ctx context.Context, org, bot grn.GRN) (connection.Answerer, error) {
	var out connection.Answerer
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		out, err = answererNamed(ctx, tx, db.New(tx), org, bot)
		return err
	})
	return out, pgxerr.Classify(err, "read who answers for a bot", nil, nil)
}

// Answerers implements connection.Store.
func (s *Store) Answerers(ctx context.Context, org grn.GRN, bots []grn.GRN) (map[grn.GRN]connection.Answerer, error) {
	out := make(map[grn.GRN]connection.Answerer, len(bots))
	if len(bots) == 0 {
		return out, nil
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		for _, bot := range bots {
			a, err := answererNamed(ctx, tx, q, org, bot)
			if err != nil {
				return err
			}
			out[bot] = a
		}
		return nil
	})
	return out, pgxerr.Classify(err, "read who answers for bots", nil, nil)
}

// answererNamed is who answers for the bot with their name, and nobody
// where that person is not an active member.
func answererNamed(ctx context.Context, tx pgx.Tx, q *db.Queries, org, bot grn.GRN) (connection.Answerer, error) {
	person, settable, err := answererOf(ctx, tx, q, org, bot)
	out := connection.Answerer{Settable: settable}
	if err != nil || person.IsZero() {
		return out, err
	}
	name, err := q.GetMemberNickname(ctx, db.GetMemberNicknameParams{OrgGrn: org.String(), UserGrn: person.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Person, out.Name = person, name
	return out, nil
}

// answererOf is the owner of an active registration, and otherwise who
// bot_answerers names, who alone can be named.
func answererOf(ctx context.Context, tx pgx.Tx, q *db.Queries, org, bot grn.GRN) (grn.GRN, bool, error) {
	owner, err := q.RegistrationOwner(ctx, db.RegistrationOwnerParams{BotGrn: bot.String(), OrgGrn: org.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		person, err := botpg.Answerer(ctx, tx, org, bot)
		return person, true, err
	}
	if err != nil {
		return grn.GRN{}, false, err
	}
	person, err := grn.Parse(owner)
	return person, false, err
}

// NameAnswerer implements connection.Store.
func (s *Store) NameAnswerer(ctx context.Context, org, bot, person grn.GRN) (connection.Answerer, error) {
	out := connection.Answerer{Person: person, Settable: true}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		_, settable, err := answererOf(ctx, tx, q, org, bot)
		if err != nil {
			return err
		}
		if !settable {
			return connection.ErrAnswerer
		}
		out.Name, err = q.LockActiveMember(ctx, db.LockActiveMemberParams{OrgGrn: org.String(), UserGrn: person.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return connection.ErrAnswerer
		}
		if err != nil {
			return err
		}
		return botpg.SetAnswerer(ctx, tx, org, bot, person)
	})
	if errors.Is(err, connection.ErrAnswerer) {
		return connection.Answerer{}, err
	}
	return out, pgxerr.Classify(err, "name who answers for a bot", nil, nil)
}
