package device_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/device"
)

func TestOutsideName_KeepsOneShortLineThatReadsOneWay(t *testing.T) {
	assert.Equal(t, "민수의 휴대폰", device.OutsideName("민수의 휴대폰"))
	assert.Equal(t, "abcdef", device.OutsideName(" a\nb\r\tc\u2028d\u202ee\u2066f "))
	assert.Equal(t, strings.Repeat("가", 100), device.OutsideName(strings.Repeat("가", 101)))
}
