package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ bot.UsageStore = (*Store)(nil)

// Usage reads the organization's month: the stops of its bots'
// workspaces it was told of.
func (s *Store) Usage(ctx context.Context, org grn.GRN) (bot.Usage, error) {
	period, err := s.q.CurrentMonth(ctx)
	if err != nil {
		return bot.Usage{}, pgxerr.Classify(err, "read the month", nil, nil)
	}
	notices, err := s.q.BotUsageNoticesThisMonth(ctx, org.String())
	if err != nil {
		return bot.Usage{}, pgxerr.Classify(err, "read bot usage notices", nil, nil)
	}
	u := bot.Usage{Organization: org, Period: period.Time.UTC(), Notices: []bot.UsageNoticeRecord{}}
	for _, n := range notices {
		u.Notices = append(u.Notices, bot.UsageNoticeRecord{Kind: n.Kind, At: n.NoticedAt.Time.UTC(),
			Bot: bot.BotGRN(org.Identifier, n.BotID)})
	}
	return u, nil
}

// ModelUsage reads the organization's month of its bots' model usage,
// summed by bot, route and model (garam#3103).
func (s *Store) ModelUsage(ctx context.Context, org grn.GRN) (bot.ModelUsageMonth, error) {
	period, err := s.q.CurrentMonth(ctx)
	if err != nil {
		return bot.ModelUsageMonth{}, pgxerr.Classify(err, "read the month", nil, nil)
	}
	rows, err := s.q.BotModelUsageThisMonth(ctx, org.String())
	if err != nil {
		return bot.ModelUsageMonth{}, pgxerr.Classify(err, "read bot model usage", nil, nil)
	}
	u := bot.ModelUsageMonth{Organization: org, Period: period.Time.UTC(), Models: []bot.ModelUsage{}}
	for _, r := range rows {
		m := bot.ModelUsage{
			Bot: bot.BotGRN(org.Identifier, r.BotID), Route: r.Route, Model: r.Model, Requests: r.Requests,
			InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, Refused: r.Refused, Limits: r.Limits,
		}
		if r.LastLimitAt.Valid {
			m.LastLimitAt = r.LastLimitAt.Time.UTC()
		}
		u.Models = append(u.Models, m)
	}
	return u, nil
}
