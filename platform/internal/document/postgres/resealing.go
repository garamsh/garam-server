package postgres

import (
	"context"
	"log/slog"
	"time"
)

// RunSealing makes a pass at once and then every interval until ctx
// ends, and hands report what is left in plaintext after each. Where
// pass is not set it makes none and only reports. Either way it takes
// the tasks sealed before their index was kept into it.
func (s *Store) RunSealing(ctx context.Context, every time.Duration, pass bool, report func(map[string]int64)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	told := false
	for {
		if err := s.takeInTasks(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "the tasks sealed before their index are not all in it, and the next pass goes on", slog.String("error", err.Error()))
		}
		if pass {
			if err := s.Seal(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "the sealing of the cowork stopped and goes on at its next pass", slog.String("error", err.Error()))
			}
		}
		left, err := s.Unsealed(ctx)
		if err == nil {
			report(left)
			total := int64(0)
			for _, n := range left {
				total += n
			}
			if total > 0 || !told {
				slog.InfoContext(ctx, "cowork rows left in plaintext", slog.Int64("rows", total), slog.Bool("sealing", pass))
			}
			told = total == 0
		} else if ctx.Err() == nil {
			slog.WarnContext(ctx, "the rows left in plaintext are not counted", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
