package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Used implements slackapp.ChannelStore.
func (s *Store) Used(ctx context.Context, w slackapp.Workspace) ([]slackapp.Channel, error) {
	rows, err := db.New(s.pool).ListUsedChannels(ctx, w.Team)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the slack channels bots were given", nil, nil)
	}
	out := make([]slackapp.Channel, len(rows))
	for i, r := range rows {
		out[i] = channelOf(db.ListChannelsRow(r))
	}
	return out, nil
}

// Found implements slackapp.ChannelStore.
func (s *Store) Found(ctx context.Context, w slackapp.Workspace, channels []slackapp.Channel) ([]slackapp.Channel, error) {
	if len(channels) == 0 {
		return nil, nil
	}
	const op = "keep the slack channels that were found"
	p := db.FindChannelsParams{TeamID: w.Team, At: stamp(channels[0].ReadAt)}
	for _, ch := range channels {
		p.Channels, p.Private, p.OtherCompany = append(p.Channels, ch.Slack), append(p.Private, ch.Private), append(p.OtherCompany, ch.Outside)
		p.AppIn, p.Names = append(p.AppIn, ch.AppIn), append(p.Names, ch.Name)
	}
	var out []slackapp.Channel
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.HoldWorkspace(ctx, db.HoldWorkspaceParams{TeamID: w.Team, OrgGrn: w.Org.String()}); err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrNotConnected, nil)
		}
		rows, err := q.FindChannels(ctx, p)
		for _, r := range rows {
			out = append(out, channelOf(db.ListChannelsRow(r)))
		}
		return err
	})
	if err != nil {
		return nil, classified(err, op)
	}
	return out, nil
}

// Bots implements slackapp.ChannelStore.
func (s *Store) Bots(ctx context.Context, channels []uuid.UUID) (map[uuid.UUID][]slackapp.ChannelBot, error) {
	const op = "read the bots of slack channels"
	ids := make([]pgtype.UUID, len(channels))
	for i, id := range channels {
		ids[i] = uid(id)
	}
	rows, err := db.New(s.pool).ListBotsOfChannels(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	bots, err := channelBots(rows)
	if err != nil {
		return nil, errorx.Wrap(err, op, errorx.KindInternal)
	}
	out := make(map[uuid.UUID][]slackapp.ChannelBot, len(channels))
	for _, b := range bots {
		out[b.Channel] = append(out[b.Channel], b)
	}
	return out, nil
}

func channelBots(rows []db.ListBotsOfChannelsRow) ([]slackapp.ChannelBot, error) {
	out := make([]slackapp.ChannelBot, len(rows))
	for i, r := range rows {
		b := slackapp.ChannelBot{Channel: r.ChannelID.Bytes, Picked: r.Picked, Off: r.Off, Connected: r.Given}
		var err error
		if b.Bot, err = grn.Parse(r.BotGrn); err != nil {
			return nil, err
		}
		if b.Face, err = faceOf(r.Name, r.Look, r.Owner); err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

// Give implements slackapp.ChannelStore. The workspace is held first, then
// the bot's connection and then the channel, as what deletes them goes.
func (s *Store) Give(ctx context.Context, g slackapp.Giving) error {
	const op = "give a bot a slack channel"
	w, id, bot := g.Workspace, uid(g.Channel), g.Bot.String()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.HoldWorkspace(ctx, db.HoldWorkspaceParams{TeamID: w.Team, OrgGrn: w.Org.String()}); err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrNoChannel, nil)
		}
		onComputer, err := q.HoldGift(ctx, db.HoldGiftParams{OrgGrn: w.Org.String(), Connection: w.Connection, BotGrn: bot})
		if err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrBotNotGiven, nil)
		}
		if onComputer {
			return slackapp.ErrBotOnComputer
		}
		picked, err := q.LockChannel(ctx, db.LockChannelParams{ID: id, OrgGrn: w.Org.String()})
		if err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrNoChannel, nil)
		}
		had, err := q.ListBotsOfChannel(ctx, id)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if len(had) == 1 && !picked.Valid && had[0] != bot {
			if err := q.PickUnnamed(ctx, db.PickUnnamedParams{ID: id, BotGrn: text(had[0])}); err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
		}
		return pgxerr.Classify(q.GiveChannel(ctx, db.GiveChannelParams{ChannelID: id, BotGrn: bot, OutsideWhenGiven: g.Outside}), op, nil, nil)
	})
	return classified(err, op)
}

// Take implements slackapp.ChannelStore.
func (s *Store) Take(ctx context.Context, org grn.GRN, channel uuid.UUID, bot grn.GRN) error {
	const op = "take a slack channel from a bot"
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		_, err := q.LockChannel(ctx, db.LockChannelParams{ID: uid(channel), OrgGrn: org.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return q.TakeChannel(ctx, db.TakeChannelParams{ChannelID: uid(channel), BotGrn: bot.String()})
	})
	return pgxerr.Classify(err, op, nil, nil)
}

// Pick implements slackapp.ChannelStore.
func (s *Store) Pick(ctx context.Context, org grn.GRN, channel uuid.UUID, bot, had grn.GRN) (grn.GRN, bool, error) {
	const op = "pick the bot of a slack channel"
	var now grn.GRN
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		picked, err := q.LockChannel(ctx, db.LockChannelParams{ID: uid(channel), OrgGrn: org.String()})
		if err != nil {
			return pgxerr.Classify(err, op, slackapp.ErrNoChannel, nil)
		}
		bots, err := q.ListBotsOfChannel(ctx, uid(channel))
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if !bot.IsZero() && !slices.Contains(bots, bot.String()) {
			return slackapp.ErrBotNotGiven
		}
		answers := picked.String
		if len(bots) == 1 {
			answers = bots[0]
		}
		if answers != "" {
			if now, err = grn.Parse(answers); err != nil {
				return errorx.Wrap(err, op, errorx.KindInternal)
			}
		}
		if now != had {
			return nil
		}
		to := pgtype.Text{String: bot.String(), Valid: !bot.IsZero()}
		return pgxerr.Classify(q.PickUnnamed(ctx, db.PickUnnamedParams{ID: uid(channel), BotGrn: to}), op, nil, nil)
	})
	if err != nil {
		return grn.GRN{}, false, classified(err, op)
	}
	return now, now == had, nil
}
