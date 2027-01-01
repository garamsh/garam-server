package cli

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/errorx"
)

// reportWaiting has t report to the gauge of the events not taken.
func reportWaiting(t *orgservice.Taker, registry prometheus.Registerer) error {
	gauge := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "garam_service_events_waiting",
		Help: "A service's events not taken into the Inbox: the age of the oldest in seconds, and how many are set aside.",
	}, []string{"service", "of"})
	if err := registry.Register(gauge); err != nil {
		return errorx.Wrap(err, "register the events gauge", errorx.KindInternal)
	}
	t.Report = func(w orgservice.Waiting) {
		gauge.WithLabelValues(t.Service, "oldest_seconds").Set(w.Oldest.Seconds())
		gauge.WithLabelValues(t.Service, "set_aside").Set(float64(w.SetAside))
	}
	return nil
}

// eventsListening wakes t when a service announces an event.
func eventsListening(t *orgservice.Taker) pglisten.Channel {
	return pglisten.Channel{
		Name: orgservice.EventsChannel,
		// What was announced while nothing listened is taken by the look.
		Connected: t.Wake,
		Notified: func(context.Context, string) error {
			t.Wake()
			return nil
		},
	}
}
