package device

import (
	"context"
	"time"
)

// Swept is how often what ended is deleted. What ended is not handed
// out meanwhile.
const Swept = time.Minute

// SweepEvery sweeps at once and then every interval until ctx ends. A
// sweep that fails is told to warn and tried again at the next.
func (s *Service) SweepEvery(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
