package automation

import (
	"slices"
	"strings"
	"time"
)

// Every is the shape of a schedule.
type Every string

// The shapes of a schedule.
const (
	EveryMinutes Every = "minutes"
	EveryHours   Every = "hours"
	EveryDay     Every = "day"
	EveryWeek    Every = "week"
)

const (
	leastMinutes = 5
	maxInterval  = 999
	maxZone      = 64
	timeOfDay    = "15:04"
)

// Schedule says when an automation is due (garam ADR-0320): every
// Interval minutes or hours, or at At of TimeZone each day or on Days of
// each week.
type Schedule struct {
	Every    Every
	Interval int
	// At is "HH:MM", and Days are from 0, a Sunday, to 6.
	At       string
	Days     []int
	TimeZone string
}

// Check answers s with only what its shape has, its days in order and
// each once, or ErrSchedule.
func (s Schedule) Check() (Schedule, error) {
	switch s.Every {
	case EveryMinutes, EveryHours:
		if s.Interval < 1 || s.Interval > maxInterval || s.Every == EveryMinutes && s.Interval < leastMinutes {
			return Schedule{}, ErrSchedule
		}
		return Schedule{Every: s.Every, Interval: s.Interval}, nil
	case EveryDay, EveryWeek:
		at, err := time.Parse(timeOfDay, s.At)
		if err != nil || at.Format(timeOfDay) != s.At {
			return Schedule{}, ErrSchedule
		}
		if _, err := zone(s.TimeZone); err != nil {
			return Schedule{}, ErrSchedule
		}
		out := Schedule{Every: s.Every, At: s.At, TimeZone: s.TimeZone}
		if s.Every == EveryDay {
			return out, nil
		}
		out.Days = slices.Compact(slices.Sorted(slices.Values(s.Days)))
		if len(out.Days) == 0 || out.Days[0] < int(time.Sunday) || out.Days[len(out.Days)-1] > int(time.Saturday) {
			return Schedule{}, ErrSchedule
		}
		return out, nil
	}
	return Schedule{}, ErrSchedule
}

// zone reads an IANA name. An empty one and "Local" are the server's own.
func zone(name string) (*time.Location, error) {
	if name == "" || len(name) > maxZone || strings.EqualFold(name, "local") {
		return nil, ErrSchedule
	}
	return time.LoadLocation(name)
}

// Next answers the first time after now at which a checked s is due.
// Times that an interval missed since last, a time it was due at or began
// from, are passed over, and it keeps its beat.
func (s Schedule) Next(last, now time.Time) (time.Time, error) {
	switch s.Every {
	case EveryMinutes, EveryHours:
		step := time.Duration(s.Interval) * time.Minute
		if s.Every == EveryHours {
			step = time.Duration(s.Interval) * time.Hour
		}
		beats := max(0, now.Sub(last)/step) + 1
		return last.Add(beats * step), nil
	}
	at, err := time.Parse(timeOfDay, s.At)
	if err != nil {
		return time.Time{}, ErrSchedule
	}
	loc, err := zone(s.TimeZone)
	if err != nil {
		return time.Time{}, ErrSchedule
	}
	year, month, day := now.In(loc).Date()
	// A week from now has every weekday, and the eighth day today's own
	// again. One more is for a day that a zone left out.
	for i := range 9 {
		// A date has its weekday in every zone.
		on := time.Date(year, month, day+i, 0, 0, 0, 0, time.UTC)
		if s.Every == EveryWeek && !slices.Contains(s.Days, int(on.Weekday())) {
			continue
		}
		due := clock(on.Year(), on.Month(), on.Day(), at.Hour(), at.Minute(), loc)
		if due.After(now) {
			return due, nil
		}
	}
	return time.Time{}, ErrSchedule
}

// clock is when a clock of loc says the time of that day. Where it says
// it twice, as the clocks go back, it is the first. Where it never does,
// as they go forward, it is as long after the clocks changed as the time
// is after the one they changed at.
func clock(year int, month time.Month, day, hour, minute int, loc *time.Location) time.Time {
	said := time.Date(year, month, day, hour, minute, 0, 0, loc)
	_, before := said.AddDate(0, 0, -1).Zone()
	first := time.Date(year, month, day, hour, minute, -before, 0, time.UTC).In(loc)
	says := func(t time.Time) bool {
		y, m, d := t.Date()
		return y == year && m == month && d == day && t.Hour() == hour && t.Minute() == minute
	}
	if says(first) && first.Before(said) || !says(said) {
		return first
	}
	return said
}
