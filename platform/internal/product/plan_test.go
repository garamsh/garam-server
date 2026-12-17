package product_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/product"
)

func intp(n int) *int { return &n }

func TestAdmit_AnOrderIsTakenBelowTheLimitsTheMakerSetAndRefusedAtEither(t *testing.T) {
	l := product.Limits{PerMonth: intp(5), PerPersonPerDay: intp(3)}

	assert.NoError(t, product.Admit(l, 0, 0, 0))
	assert.NoError(t, product.Admit(l, 2, 4, 0))
	assert.ErrorIs(t, product.Admit(l, 0, 5, 0), product.ErrReceiveLimit, "the month's limit is the count it names")
	assert.ErrorIs(t, product.Admit(l, 3, 0, 0), product.ErrPlaceLimit)
	assert.ErrorIs(t, product.Admit(l, 3, 5, 0), product.ErrPlaceLimit, "the person's limit is told first")
}

func TestAdmit_AnUnsetLimitRefusesNothing(t *testing.T) {
	assert.NoError(t, product.Admit(product.Limits{}, 1000000, 1000000, 0))
	assert.NoError(t, product.Admit(product.Limits{PerMonth: intp(1)}, 1000000, 0, 0), "the person's limit is unset")
	assert.NoError(t, product.Admit(product.Limits{PerPersonPerDay: intp(1)}, 0, 1000000, 0), "the month's limit is unset")
}

func TestAdmit_AMakerWhoseBotsSpentTheirHoursTakesNoMoreOrders(t *testing.T) {
	l := product.Limits{BotHoursPerMonth: intp(2)}

	assert.NoError(t, product.Admit(l, 0, 0, 119))
	assert.ErrorIs(t, product.Admit(l, 0, 0, 120), product.ErrBotTimeLimit, "the limit is the hours it names")
	assert.NoError(t, product.Admit(product.Limits{}, 0, 0, 1000000), "unset, the bots' time refuses nothing")
	assert.ErrorIs(t, product.Admit(product.Limits{PerMonth: intp(1), BotHoursPerMonth: intp(1)}, 0, 1, 60), product.ErrReceiveLimit, "the month's orders are told first")
}

func TestLimitsValid_ALimitIsWholeFromOneToAMillionOrNone(t *testing.T) {
	assert.NoError(t, product.Limits{}.Valid())
	assert.NoError(t, product.Limits{PerMonth: intp(1), PerPersonPerDay: intp(product.MaxLimit)}.Valid())
	for _, bad := range []int{0, -1, product.MaxLimit + 1} {
		assert.ErrorIs(t, product.Limits{PerMonth: intp(bad)}.Valid(), product.ErrLimitValue, bad)
		assert.ErrorIs(t, product.Limits{PerPersonPerDay: intp(bad)}.Valid(), product.ErrLimitValue, bad)
		assert.ErrorIs(t, product.Limits{BotHoursPerMonth: intp(bad)}.Valid(), product.ErrLimitValue, bad)
	}
}

func TestPeriod_IsTheCalendarMonthInUTC(t *testing.T) {
	seoul := time.FixedZone("KST", 9*3600)
	since, until := product.Period(time.Date(2026, 12, 1, 5, 0, 0, 0, seoul))

	assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), since, "five in the morning in Seoul is still November in UTC")
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), until)
	_, until = product.Period(time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC))
	assert.Equal(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), until)
}
