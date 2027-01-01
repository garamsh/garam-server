package automation_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/automation"
)

func TestSchedule_CheckRefusesWhatIsNoSchedule(t *testing.T) {
	daily := automation.Schedule{Every: automation.EveryDay, At: "09:00", TimeZone: "Asia/Seoul"}
	with := func(change func(*automation.Schedule)) automation.Schedule {
		s := daily
		change(&s)
		return s
	}
	for name, s := range map[string]automation.Schedule{
		"none":                    {},
		"a shape of its own":      {Every: "month"},
		"every 4 minutes":         {Every: automation.EveryMinutes, Interval: 4},
		"no interval":             {Every: automation.EveryHours},
		"every 1000 hours":        {Every: automation.EveryHours, Interval: 1000},
		"no time":                 with(func(s *automation.Schedule) { s.At = "" }),
		"no hour like it":         with(func(s *automation.Schedule) { s.At = "24:00" }),
		"one digit":               with(func(s *automation.Schedule) { s.At = "9:00" }),
		"no time zone":            with(func(s *automation.Schedule) { s.TimeZone = "" }),
		"the server's time zone":  with(func(s *automation.Schedule) { s.TimeZone = "Local" }),
		"a time zone nobody has":  with(func(s *automation.Schedule) { s.TimeZone = "Mars/Base" }),
		"a file beside the zones": with(func(s *automation.Schedule) { s.TimeZone = "../zoneinfo/UTC" }),
		"weekly on no day":        with(func(s *automation.Schedule) { s.Every = automation.EveryWeek }),
		"weekly on an eighth day": with(func(s *automation.Schedule) { s.Every, s.Days = automation.EveryWeek, []int{1, 7} }),
		"weekly before a Sunday":  with(func(s *automation.Schedule) { s.Every, s.Days = automation.EveryWeek, []int{-1} }),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.Check()
			assert.ErrorIs(t, err, automation.ErrSchedule)
		})
	}
}

func TestSchedule_CheckKeepsWhatItsShapeHas(t *testing.T) {
	got, err := automation.Schedule{Every: automation.EveryMinutes, Interval: 5, At: "09:00", Days: []int{1}, TimeZone: "x"}.Check()
	require.NoError(t, err)
	assert.Equal(t, automation.Schedule{Every: automation.EveryMinutes, Interval: 5}, got)
	got, err = automation.Schedule{Every: automation.EveryWeek, Interval: 3, At: "09:00", Days: []int{5, 1, 5}, TimeZone: "Asia/Seoul"}.Check()
	require.NoError(t, err)
	assert.Equal(t, automation.Schedule{Every: automation.EveryWeek, At: "09:00", Days: []int{1, 5}, TimeZone: "Asia/Seoul"}, got)
	got, err = automation.Schedule{Every: automation.EveryDay, At: "09:00", Days: []int{5}, TimeZone: "UTC"}.Check()
	require.NoError(t, err)
	assert.Equal(t, automation.Schedule{Every: automation.EveryDay, At: "09:00", TimeZone: "UTC"}, got)
}

func TestSchedule_Next(t *testing.T) {
	at := func(s string) time.Time {
		t.Helper()
		out, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		return out
	}
	berlin := func(hhmm string) automation.Schedule {
		return automation.Schedule{Every: automation.EveryDay, At: hhmm, TimeZone: "Europe/Berlin"}
	}
	monday := automation.Schedule{Every: automation.EveryWeek, At: "09:00", Days: []int{1}, TimeZone: "Asia/Seoul"}
	tests := map[string]struct {
		s               automation.Schedule
		last, now, want string
	}{
		"an interval from when it began": {automation.Schedule{Every: automation.EveryMinutes, Interval: 5},
			"2027-01-04T00:00:30Z", "2027-01-04T00:00:30Z", "2027-01-04T00:05:30Z"},
		"an interval keeps its beat over times it missed": {automation.Schedule{Every: automation.EveryHours, Interval: 2},
			"2027-01-04T00:00:00Z", "2027-01-04T07:10:00Z", "2027-01-04T08:00:00Z"},
		"an interval is due after now": {automation.Schedule{Every: automation.EveryHours, Interval: 2},
			"2027-01-04T00:00:00Z", "2027-01-04T02:00:00Z", "2027-01-04T04:00:00Z"},
		"a time of today": {berlin("09:00"), "", "2027-01-04T07:59:59Z", "2027-01-04T08:00:00Z"},
		"the time itself is over": {berlin("09:00"), "", "2027-01-04T08:00:00Z",
			"2027-01-05T08:00:00Z"},
		"a day of the zone's own": {monday, "", "2027-01-03T20:00:00Z", "2027-01-04T00:00:00Z"},
		"a week on":               {monday, "", "2027-01-04T00:00:00Z", "2027-01-11T00:00:00Z"},
		"a time as the clocks go forward": {berlin("02:30"), "", "2027-03-27T12:00:00Z",
			"2027-03-28T01:30:00Z"}, // 03:30, the clocks having gone from 2 to 3
		"as the clocks of New York go forward": {automation.Schedule{Every: automation.EveryDay, At: "02:30", TimeZone: "America/New_York"}, "",
			"2027-03-13T12:00:00Z", "2027-03-14T07:30:00Z"}, // 03:30
		"the day after they went forward": {berlin("02:30"), "", "2027-03-28T01:30:00Z", "2027-03-29T00:30:00Z"},
		"later on the day they go forward": {berlin("09:00"), "", "2027-03-27T12:00:00Z",
			"2027-03-28T07:00:00Z"},
		"a time as the clocks go back, the first of two": {berlin("02:30"), "", "2027-10-30T12:00:00Z",
			"2027-10-31T00:30:00Z"},
		"and not the second": {berlin("02:30"), "", "2027-10-31T00:30:00Z", "2027-11-01T01:30:00Z"},
		"later on the day they go back": {berlin("09:00"), "", "2027-10-30T12:00:00Z",
			"2027-10-31T08:00:00Z"},
		"a day the zone left out is due as the next begins": {
			automation.Schedule{Every: automation.EveryDay, At: "09:00", TimeZone: "Pacific/Apia"}, "",
			"2011-12-29T19:00:00Z", "2011-12-30T19:00:00Z"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			now := at(tt.now)
			last := now
			if tt.last != "" {
				last = at(tt.last)
			}
			s, err := tt.s.Check()
			require.NoError(t, err)
			got, err := s.Next(last, now)
			require.NoError(t, err)
			assert.Equal(t, at(tt.want), got.UTC())
		})
	}
}
