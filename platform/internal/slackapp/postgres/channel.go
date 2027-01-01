package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ slackapp.ChannelStore = (*Store)(nil)

// Given implements slackapp.ChannelStore.
func (s *Store) Given(ctx context.Context, org, bot grn.GRN) ([]slackapp.Given, error) {
	const op = "list the slack channels of a bot"
	rows, err := db.New(s.pool).ListGivenChannels(ctx, db.ListGivenChannelsParams{BotGrn: bot.String(), OrgGrn: org.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]slackapp.Given, len(rows))
	for i, r := range rows {
		w, err := workspaceOf(db.SlackWorkspace{TeamID: r.TeamID, OrgGrn: r.OrgGrn, Name: r.Connection, BotUser: r.BotUser, InstalledAt: r.InstalledAt})
		if err != nil {
			return nil, err
		}
		out[i] = slackapp.Given{Workspace: w, OutsideWhenGiven: r.OutsideWhenGiven,
			Channel: channelOf(db.ListChannelsRow{ID: r.ID, Channel: r.Channel, Private: r.Private, OtherCompany: r.OtherCompany, AppIn: r.AppIn, Name: r.Name, ReadAt: r.ReadAt})}
	}
	return out, nil
}

// Channels implements slackapp.ChannelStore.
func (s *Store) Channels(ctx context.Context, w slackapp.Workspace, ids []uuid.UUID) ([]slackapp.Channel, error) {
	wanted := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		wanted[i] = uid(id)
	}
	rows, err := db.New(s.pool).ListChannels(ctx, db.ListChannelsParams{TeamID: w.Team, Ids: wanted})
	if err != nil {
		return nil, pgxerr.Classify(err, "read slack channels", nil, nil)
	}
	out := make([]slackapp.Channel, len(rows))
	for i, r := range rows {
		out[i] = channelOf(r)
	}
	return out, nil
}

func channelOf(r db.ListChannelsRow) slackapp.Channel {
	return slackapp.Channel{ID: r.ID.Bytes, Slack: r.Channel, ReadAt: r.ReadAt.Time,
		Facts: slackapp.Facts{Private: r.Private.Bool, Outside: r.OtherCompany.Bool, AppIn: r.AppIn.Bool, Name: r.Name.String}}
}

// KeepChannels implements slackapp.ChannelStore.
func (s *Store) KeepChannels(ctx context.Context, channels []slackapp.Channel) error {
	if len(channels) == 0 {
		return nil
	}
	p := db.KeepChannelsParams{At: stamp(channels[0].ReadAt)}
	for _, ch := range channels {
		p.Ids, p.Private, p.OtherCompany = append(p.Ids, uid(ch.ID)), append(p.Private, ch.Private), append(p.OtherCompany, ch.Outside)
		p.AppIn, p.Names = append(p.AppIn, ch.AppIn), append(p.Names, ch.Name)
	}
	return pgxerr.Classify(db.New(s.pool).KeepChannels(ctx, p), "keep slack channels", nil, nil)
}

// Person implements slackapp.ChannelStore.
func (s *Store) Person(ctx context.Context, org, user grn.GRN) (slackapp.Person, bool, error) {
	row, err := db.New(s.pool).GetRooms(ctx, db.GetRoomsParams{OrgGrn: org.String(), UserGrn: user.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return slackapp.Person{}, false, nil
	}
	if err != nil {
		return slackapp.Person{}, false, pgxerr.Classify(err, "read a slack person", nil, nil)
	}
	return slackapp.Person{SlackUser: row.SlackUser, Rooms: row.Rooms, RoomsAt: row.RoomsAt.Time}, true, nil
}

// KeepRooms implements slackapp.ChannelStore.
func (s *Store) KeepRooms(ctx context.Context, w slackapp.Workspace, p slackapp.Person) error {
	err := db.New(s.pool).KeepRooms(ctx, db.KeepRoomsParams{TeamID: w.Team, SlackUser: p.SlackUser, Rooms: p.Rooms, At: stamp(p.RoomsAt)})
	return pgxerr.Classify(err, "keep the slack channels of a person", nil, nil)
}

// Forget implements slackapp.ChannelStore.
func (s *Store) Forget(ctx context.Context, before time.Time) error {
	q := db.New(s.pool)
	return pgxerr.Classify(errors.Join(q.ForgetChannels(ctx, stamp(before)), q.ForgetRooms(ctx, stamp(before)),
		q.ForgetNames(ctx, stamp(before))), "forget what slack answered", nil, nil)
}

// Face implements slackapp.ChannelStore.
func (s *Store) Face(ctx context.Context, org, bot grn.GRN) (slackapp.Face, error) {
	const op = "read how a bot is shown"
	row, err := db.New(s.pool).GetBotFace(ctx, db.GetBotFaceParams{BotGrn: bot.String(), OrgGrn: org.String()})
	if err != nil {
		return slackapp.Face{}, pgxerr.Classify(err, op, nil, nil)
	}
	return faceOf(row.Name, row.Look, row.Owner)
}

func faceOf(name string, look []byte, owner pgtype.Text) (slackapp.Face, error) {
	out := slackapp.Face{Name: name}
	var err error
	if out.Look, err = botlook.FromColumn(look); err != nil {
		return slackapp.Face{}, err
	}
	if owner.Valid {
		if out.Owner, err = grn.Parse(owner.String); err != nil {
			return slackapp.Face{}, errorx.Wrap(err, "read how a bot is shown", errorx.KindInternal)
		}
	}
	return out, nil
}

// TakeTurn implements slackapp.ChannelStore.
func (s *Store) TakeTurn(ctx context.Context, id uuid.UUID, within time.Duration) (time.Duration, bool, error) {
	wait, err := db.New(s.pool).TakeTurn(ctx, db.TakeTurnParams{ID: uid(id), Within: interval(within)})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, pgxerr.Classify(err, "take a turn to post to slack", nil, nil)
	}
	return time.Duration(wait.Microseconds) * time.Microsecond, true, nil
}

// HoldBack implements slackapp.ChannelStore.
func (s *Store) HoldBack(ctx context.Context, id uuid.UUID, held time.Duration) error {
	err := db.New(s.pool).HoldBack(ctx, db.HoldBackParams{ID: uid(id), Held: interval(held)})
	return pgxerr.Classify(err, "hold posts back from a slack channel", nil, nil)
}

// Picture implements slackapp.ChannelStore.
func (s *Store) Picture(ctx context.Context, w slackapp.Workspace, look botlook.Look) ([]byte, error) {
	const op = "read the address of a bot's picture"
	column, err := look.Column()
	if err != nil {
		return nil, err
	}
	q := db.New(s.pool)
	id, err := q.GetPictureOf(ctx, db.GetPictureOfParams{TeamID: w.Team, Look: column})
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, pgxerr.Classify(err, op, nil, nil)
	}
	fresh := make([]byte, 16)
	// It never fails (crypto/rand since Go 1.24).
	_, _ = rand.Read(fresh)
	if err := q.AddPicture(ctx, db.AddPictureParams{ID: fresh, TeamID: w.Team, Look: column}); err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	// Another may have made one meanwhile.
	id, err = q.GetPictureOf(ctx, db.GetPictureOfParams{TeamID: w.Team, Look: column})
	return id, pgxerr.Classify(err, op, nil, nil)
}

// PictureAt implements slackapp.ChannelStore.
func (s *Store) PictureAt(ctx context.Context, id []byte) (botlook.Look, bool, error) {
	column, err := db.New(s.pool).GetPicture(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return botlook.Look{}, false, nil
	}
	if err != nil {
		return botlook.Look{}, false, pgxerr.Classify(err, "read a bot's picture", nil, nil)
	}
	look, err := botlook.FromColumn(column)
	return look, err == nil, err
}

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}
