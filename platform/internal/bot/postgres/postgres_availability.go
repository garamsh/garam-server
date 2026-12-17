package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AvailabilityChannel is the Postgres channel a change of a bot's
// availability is announced on, with the bot's GRN as payload.
const AvailabilityChannel = "garam_bot_availability"

// Compile-time check that Store keeps availability.
var _ bot.AvailabilityStore = (*Store)(nil)

// BotPlace answers the instance the live Bot declaration of bot is
// placed on.
func (s *Store) BotPlace(ctx context.Context, botGRN grn.GRN) (grn.GRN, error) {
	place, err := s.q.GetBotPlace(ctx, botGRN.Identifier)
	if errors.Is(err, pgx.ErrNoRows) || botGRN != bot.BotGRN(botGRN.Organization, botGRN.Identifier) {
		return grn.GRN{}, bot.ErrBotNotFound
	}
	if err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "get bot place", nil, nil)
	}
	return storedGRN(place)
}

// EvaluateAvailability judges every live Bot declaration of g at the
// database's time, in one transaction holding g's row.
func (s *Store) EvaluateAvailability(ctx context.Context, g grn.GRN, contact *time.Time) error {
	return s.inTx(ctx, g, app.ErrInstanceNotFound, func(q *db.Queries, now time.Time) error {
		ids, err := q.ListLiveBotIDs(ctx, g.String())
		if err != nil {
			return pgxerr.Classify(err, "list live bot ids", nil, nil)
		}
		if len(ids) == 0 {
			return nil
		}
		evidence := bot.AvailabilityEvidence{LastContactAt: contact}
		kept, err := q.GetReportArrival(ctx, g.String())
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "get report arrival", nil, nil)
		default:
			var r bot.Report
			if err := json.Unmarshal(kept.Report, &r); err != nil {
				return errorx.Wrap(err, "decode report", errorx.KindDataLoss)
			}
			evidence.Report, evidence.ReceivedAt = &r, kept.ReceivedAt.Time
		}
		for _, id := range ids {
			if err := judgeOne(ctx, q, g, id, bot.Judge(id, evidence, now), now); err != nil {
				return err
			}
		}
		return nil
	})
}

// judgeOne writes v as id's availability where it differs from the
// kept one in status or reason, and announces the change.
func judgeOne(ctx context.Context, q *db.Queries, place grn.GRN, id string, v bot.Verdict, now time.Time) error {
	generation := pgtype.Int8{}
	if v.ObservedGeneration != nil {
		generation = pgtype.Int8{Int64: *v.ObservedGeneration, Valid: true}
	}
	kept, err := q.GetAvailabilityKept(ctx, id)
	if err == nil && kept.Status == string(v.Status) && kept.Reason == v.Reason {
		return pgxerr.Classify(q.RefreshAvailability(ctx, db.RefreshAvailabilityParams{
			BotID: id, ObservedGeneration: generation, Reported: v.Reported}), "refresh availability", nil, nil)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return pgxerr.Classify(err, "get kept availability", nil, nil)
	}
	if kind := v.Notice(); kind != "" && !garamUnknown(kept) {
		// Each change into a stop or a refusal is one, told once to the
		// organization of a metered instance (garam#2902, #2744). A return
		// to it from garam's own Unknown, the place silent or its report
		// stale, is the one already told.
		if _, err := q.RecordBotNotice(ctx, db.RecordBotNoticeParams{
			InstanceGrn: place.String(), BotID: id, Kind: kind,
		}); err != nil {
			return pgxerr.Classify(err, "record "+kind+" notice", nil, nil)
		}
	}
	if err := q.WriteAvailability(ctx, db.WriteAvailabilityParams{
		BotID: id, Status: string(v.Status), Reason: v.Reason, ObservedGeneration: generation,
		Since: pgxtype.Timestamptz(now), Reported: v.Reported,
	}); err != nil {
		return pgxerr.Classify(err, "write availability", nil, nil)
	}
	return pgxerr.Classify(q.NotifyAvailability(ctx, bot.BotGRN(place.Organization, id).String()),
		"notify availability", nil, nil)
}

// garamUnknown reports whether kept is an Unknown garam gave by its own
// clock, the place silent or its report stale.
func garamUnknown(kept db.GetAvailabilityKeptRow) bool {
	return kept.Status == string(bot.AvailabilityUnknown) &&
		(kept.Reason == bot.ReasonPlaceUnreachable || kept.Reason == bot.ReasonReportStale)
}

// Availability reads what was last judged of g.
func (s *Store) Availability(ctx context.Context, g grn.GRN) (bot.Availability, error) {
	row, err := s.q.GetAvailability(ctx, g.Identifier)
	if errors.Is(err, pgx.ErrNoRows) || g != bot.BotGRN(g.Organization, g.Identifier) {
		return bot.Availability{}, bot.ErrBotNotFound
	}
	if err != nil {
		return bot.Availability{}, pgxerr.Classify(err, "get availability", nil, nil)
	}
	place, err := storedGRN(row.InstanceGrn)
	if err != nil {
		return bot.Availability{}, err
	}
	a := bot.Availability{
		Bot: g, Place: place, Since: row.Since.Time.UTC(), Version: row.Version,
		Verdict: bot.Verdict{Status: bot.AvailabilityStatus(row.Status), Reason: row.Reason, Reported: row.Reported},
	}
	if row.ObservedGeneration.Valid {
		a.Verdict.ObservedGeneration = &row.ObservedGeneration.Int64
	}
	if row.ReportObservedAt.Valid {
		a.ObservedAt = row.ReportObservedAt.Time.UTC()
	}
	return a, nil
}

// InstancesWithBots answers the instances a live Bot declaration is
// placed on.
func (s *Store) InstancesWithBots(ctx context.Context) ([]grn.GRN, error) {
	rows, err := s.q.ListInstancesWithBots(ctx)
	if err != nil {
		return nil, pgxerr.Classify(err, "list instances with bots", nil, nil)
	}
	places := make([]grn.GRN, 0, len(rows))
	for _, r := range rows {
		g, err := storedGRN(r)
		if err != nil {
			return nil, err
		}
		places = append(places, g)
	}
	return places, nil
}
