package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ bot.UsageStore = (*Store)(nil)

// limit is the organization's own limit, else defaultHours.
func (s *Store) limit(ctx context.Context, org grn.GRN, defaultHours int) (int, error) {
	own, err := s.q.BotUsageLimitOverride(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultHours, nil
	}
	if err != nil {
		return 0, pgxerr.Classify(err, "read bot usage limit", nil, nil)
	}
	return int(own), nil
}

// Admit counts one bot-hour of the instance's organization where the
// instance is metered, in the one statement that also checks the limit.
func (s *Store) Admit(ctx context.Context, instance grn.GRN, defaultHours int) (bot.Admission, error) {
	metered, err := s.q.InstanceMetered(ctx, instance.String())
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !metered {
		return bot.Admission{}, nil
	}
	if err != nil {
		return bot.Admission{}, pgxerr.Classify(err, "read instance metering", nil, nil)
	}
	org := grn.Org(instance.Organization)
	limit, err := s.limit(ctx, org, defaultHours)
	if err != nil {
		return bot.Admission{}, err
	}
	a := bot.Admission{Metered: true, Organization: org, Limit: limit}
	hours, err := s.q.CountBotHour(ctx, db.CountBotHourParams{OrgGrn: org.String(), HourLimit: int32(limit)})
	if err == nil {
		a.Granted, a.Hours = true, int(hours)
		return a, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return bot.Admission{}, pgxerr.Classify(err, "count bot hour", nil, nil)
	}
	used, err := s.q.BotUsageThisMonth(ctx, org.String())
	if err != nil {
		return bot.Admission{}, pgxerr.Classify(err, "read bot usage", nil, nil)
	}
	a.Hours = int(used.Hours)
	return a, nil
}

// Notice keeps the notice for the organization's month once.
func (s *Store) Notice(ctx context.Context, org grn.GRN, kind string) (bool, error) {
	rows, err := s.q.RecordBotUsageNotice(ctx, db.RecordBotUsageNoticeParams{OrgGrn: org.String(), Kind: kind})
	if err != nil {
		return false, pgxerr.Classify(err, "record bot usage notice", nil, nil)
	}
	return rows == 1, nil
}

// RevokeMeteredBotTokens deletes the bot tokens of the organization's
// metered instances.
func (s *Store) RevokeMeteredBotTokens(ctx context.Context, org grn.GRN) error {
	if err := s.q.DeleteMeteredBotTokens(ctx, pgtype.Text{String: org.String(), Valid: true}); err != nil {
		return pgxerr.Classify(err, "revoke metered bot tokens", nil, nil)
	}
	return nil
}

// Usage reads the organization's month.
func (s *Store) Usage(ctx context.Context, org grn.GRN, defaultHours int) (bot.Usage, error) {
	limit, err := s.limit(ctx, org, defaultHours)
	if err != nil {
		return bot.Usage{}, err
	}
	used, err := s.q.BotUsageThisMonth(ctx, org.String())
	if err != nil {
		return bot.Usage{}, pgxerr.Classify(err, "read bot usage", nil, nil)
	}
	notices, err := s.q.BotUsageNoticesThisMonth(ctx, org.String())
	if err != nil {
		return bot.Usage{}, pgxerr.Classify(err, "read bot usage notices", nil, nil)
	}
	u := bot.Usage{Organization: org, Period: used.Period.Time.UTC(), Hours: int(used.Hours), Limit: limit,
		Notices: []bot.UsageNoticeRecord{}}
	for _, n := range notices {
		notice := bot.UsageNoticeRecord{Kind: n.Kind, At: n.NoticedAt.Time.UTC()}
		if n.BotID != "" {
			notice.Bot = bot.BotGRN(org.Identifier, n.BotID)
		}
		u.Notices = append(u.Notices, notice)
	}
	return u, nil
}

// SetMetered puts the instance on the default cluster, or takes it
// off, so that its bot-token exchanges are counted or not.
func (s *Store) SetMetered(ctx context.Context, instance grn.GRN, metered bool) error {
	rows, err := s.q.SetInstanceMetered(ctx, db.SetInstanceMeteredParams{Metered: metered, InstanceGrn: instance.String()})
	if err != nil {
		return pgxerr.Classify(err, "set instance metered", nil, nil)
	}
	if rows == 0 {
		return errorx.New(errorx.KindNotFound, "no such instance")
	}
	return nil
}

// SetLimit records the organization's own limit in bot-hours a month,
// which replaces the deployment's default.
func (s *Store) SetLimit(ctx context.Context, org grn.GRN, hours int) error {
	if err := s.q.SetBotUsageLimit(ctx, db.SetBotUsageLimitParams{OrgGrn: org.String(), Hours: int32(hours)}); err != nil {
		return pgxerr.Classify(err, "set bot usage limit", nil, nil)
	}
	return nil
}

// ClearLimit removes the organization's own limit, so the default
// applies again.
func (s *Store) ClearLimit(ctx context.Context, org grn.GRN) error {
	rows, err := s.q.DeleteBotUsageLimit(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "clear bot usage limit", nil, nil)
	}
	if rows == 0 {
		return errorx.New(errorx.KindNotFound, "the organization has no limit of its own")
	}
	return nil
}
