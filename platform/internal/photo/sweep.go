package photo

import (
	"context"
	"time"
)

// Cleared is how often the objects of photos that are nobody's are
// deleted.
const Cleared = time.Hour

// SweepEvery clears now and then every interval until ctx ends.
func SweepEvery(ctx context.Context, s Service, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := s.Clear(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
