package agentemail_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

var (
	began = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	there = agentemail.Finding{Value: agentemail.Present, Signing: agentemail.Present, Seen: true}
	gone  = agentemail.Finding{Value: agentemail.Absent, Signing: agentemail.Present, Seen: true}
	mute  = agentemail.Finding{Value: agentemail.Unanswered, Signing: agentemail.Unanswered}
)

// step is one look, after began.
type step struct {
	after time.Duration
	found agentemail.Finding
	want  agentemail.State
}

func TestJudge(t *testing.T) {
	const day = 24 * time.Hour
	unsigned := agentemail.Finding{Value: agentemail.Present, Signing: agentemail.Absent, Seen: true}
	tests := []struct {
		name  string
		from  agentemail.State
		steps []step
	}{
		{"pending connects on the value and the service's sight", agentemail.StatePending, []step{
			{time.Minute, there, agentemail.StateConnected},
		}},
		{"what the service says alone never connects", agentemail.StatePending, []step{
			{time.Minute, gone, agentemail.StatePending},
		}},
		{"the value alone does not connect", agentemail.StatePending, []step{
			{time.Minute, agentemail.Finding{Value: agentemail.Present, Signing: agentemail.Present}, agentemail.StatePending},
		}},
		{"pending ends after 7 days", agentemail.StatePending, []step{
			{7*day - time.Minute, gone, agentemail.StatePending},
			{7 * day, there, agentemail.StateEnded},
		}},
		{"one look without the value doubts, a second 10 minutes later stops", agentemail.StateConnected, []step{
			{0, gone, agentemail.StateDoubted},
			{9 * time.Minute, gone, agentemail.StateDoubted},
			{10 * time.Minute, gone, agentemail.StateStopped},
		}},
		{"a signing record that is gone counts as the value", agentemail.StateConnected, []step{
			{0, unsigned, agentemail.StateDoubted},
			{10 * time.Minute, unsigned, agentemail.StateStopped},
		}},
		{"there again, it goes on", agentemail.StateConnected, []step{
			{0, gone, agentemail.StateDoubted},
			{10 * time.Minute, gone, agentemail.StateStopped},
			{6 * day, there, agentemail.StateConnected},
			{8 * day, gone, agentemail.StateDoubted},
		}},
		{"gone for 7 days ends", agentemail.StateConnected, []step{
			{0, gone, agentemail.StateDoubted},
			{10 * time.Minute, gone, agentemail.StateStopped},
			{7*day - time.Minute, gone, agentemail.StateStopped},
			{7 * day, gone, agentemail.StateEnded},
			{8 * day, there, agentemail.StateEnded},
		}},
		{"no answer for 24 hours stops, for 7 days ends", agentemail.StateConnected, []step{
			{0, mute, agentemail.StateConnected},
			{day - time.Minute, mute, agentemail.StateConnected},
			{day, mute, agentemail.StateStopped},
			{7 * day, mute, agentemail.StateEnded},
		}},
		{"no answer is not the answer without the value", agentemail.StateConnected, []step{
			{0, gone, agentemail.StateDoubted},
			{10 * time.Minute, mute, agentemail.StateDoubted},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := agentemail.Domain{State: tt.from, CreatedAt: began}
			for _, s := range tt.steps {
				d, _ = agentemail.Judge(d, s.found, began.Add(s.after))
				assert.Equal(t, s.want, d.State, "after %s", s.after)
			}
		})
	}
}

func TestJudge_AnotherOrganizationsValue(t *testing.T) {
	rival := uuid.New()
	taken := agentemail.Finding{Value: agentemail.Absent, Signing: agentemail.Present, Rival: rival, Seen: true}
	d := agentemail.Domain{State: agentemail.StateConnected, CreatedAt: began}

	d, heir := agentemail.Judge(d, taken, began)
	assert.Equal(t, agentemail.StateStopped, d.State, "one look stops")
	assert.Equal(t, uuid.Nil, heir)
	assert.Equal(t, began.Add(10*time.Minute), d.NextLookAt)

	d, heir = agentemail.Judge(d, taken, began.Add(9*time.Minute))
	assert.Equal(t, agentemail.StateStopped, d.State, "not before 10 minutes")
	assert.Equal(t, uuid.Nil, heir)

	d, heir = agentemail.Judge(d, taken, began.Add(10*time.Minute))
	assert.Equal(t, agentemail.StateEnded, d.State)
	assert.Equal(t, rival, heir)

	both := agentemail.Finding{Value: agentemail.Present, Signing: agentemail.Present, Rival: rival, Seen: true}
	kept, heir := agentemail.Judge(agentemail.Domain{State: agentemail.StateConnected}, both, began)
	assert.Equal(t, agentemail.StateConnected, kept.State, "with both values the first keeps the name")
	assert.Equal(t, uuid.Nil, heir)
}

func TestName(t *testing.T) {
	got, err := agentemail.Name(" Agents.Bücher.example. ", "garam.test")
	assert.NoError(t, err)
	assert.Equal(t, "agents.xn--bcher-kva.example", got)
	for _, refused := range []string{"localhost", "garam.test", "Garam.Test", "a..b", "-a.com", "a_b.com", "127.0.0.1", ""} {
		_, err := agentemail.Name(refused, "garam.test")
		assert.ErrorIs(t, err, agentemail.ErrName, "%q", refused)
	}
	_, err = agentemail.Name("agents.garam.test", "garam.test")
	assert.NoError(t, err, "a name under garam's own is connected as any other")
}
