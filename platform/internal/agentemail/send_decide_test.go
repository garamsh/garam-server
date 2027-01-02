package agentemail_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

func TestDecideSend(t *testing.T) {
	good := agentemail.SendFacts{
		On: true, Value: agentemail.PolicyAllow, Held: true, Confirmed: true,
		Domain:     agentemail.StateConnected,
		SendLimits: agentemail.SendLimits{Bot: 3, Org: 200, Deployment: 1000},
	}
	draft := agentemail.Draft{To: []string{"kim@elsewhere.test"}}
	person := agentemail.Asking{PersonBegan: true}

	for name, tt := range map[string]struct {
		change  func(*agentemail.SendFacts)
		pressed bool
		state   agentemail.SendState
		err     error
	}{
		"goes":                                 {state: agentemail.SendSending},
		"off":                                  {change: func(f *agentemail.SendFacts) { f.On = false }, err: agentemail.ErrOff},
		"an address not held":                  {change: func(f *agentemail.SendFacts) { f.Held = false }, err: agentemail.ErrNoFrom},
		"an unconfirmed address":               {change: func(f *agentemail.SendFacts) { f.Confirmed = false }, err: agentemail.ErrFromDomainState},
		"a pending domain":                     {change: func(f *agentemail.SendFacts) { f.Domain = agentemail.StatePending }, err: agentemail.ErrFromDomainState},
		"a stopped domain":                     {change: func(f *agentemail.SendFacts) { f.Domain = agentemail.StateStopped }, err: agentemail.ErrFromDomainState},
		"a doubted domain delays":              {change: func(f *agentemail.SendFacts) { f.Domain = agentemail.StateDoubted }, state: agentemail.SendDelayed},
		"a domain not looked at lately delays": {change: func(f *agentemail.SendFacts) { f.Stale = true }, state: agentemail.SendDelayed},
		"a stopped organization":               {change: func(f *agentemail.SendFacts) { f.Stopped = true }, err: agentemail.ErrSendingStopped},
		"a bounced address": {change: func(f *agentemail.SendFacts) {
			f.Returned = []agentemail.ReturnKind{agentemail.ReturnBounce}
		}, err: agentemail.ErrRecipientReturned},
		"a report is named before a bounce": {change: func(f *agentemail.SendFacts) {
			f.Returned = []agentemail.ReturnKind{agentemail.ReturnBounce, agentemail.ReturnComplaint}
		}, err: agentemail.ErrRecipientReported},
		"an address that forwards to the bot": {change: func(f *agentemail.SendFacts) { f.Self = true }, err: agentemail.ErrRecipientSelf},
		"always ask waits":                    {change: func(f *agentemail.SendFacts) { f.Value = agentemail.PolicyAsk }, state: agentemail.SendWaiting},
		"a press lifts the wait": {change: func(f *agentemail.SendFacts) { f.Value = agentemail.PolicyAsk },
			pressed: true, state: agentemail.SendSending},
		"a press lifts no refusal": {change: func(f *agentemail.SendFacts) { f.Stopped = true },
			pressed: true, err: agentemail.ErrSendingStopped},
	} {
		t.Run(name, func(t *testing.T) {
			facts := good
			if tt.change != nil {
				tt.change(&facts)
			}
			state, why, err := agentemail.DecideSend(facts, person, draft, tt.pressed)
			assert.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.state, state)
			assert.Equal(t, tt.state == agentemail.SendWaiting, len(why) > 0)
		})
	}
}

func TestSendLimits_Within(t *testing.T) {
	limits := agentemail.SendLimits{Bot: 3, Org: 5, Deployment: 8}
	require.NoError(t, limits.Within(agentemail.Counted{Bot: 1, Org: 3, Deployment: 6}, 2))

	for name, counted := range map[string]agentemail.Counted{
		"the bot":          {Bot: 2, BotFrees: time.Hour},
		"the organization": {Org: 4, OrgFrees: time.Hour},
		"the deployment":   {Deployment: 7, DeploymentFrees: time.Hour},
		"the longest wait of those passed": {
			Bot: 2, BotFrees: time.Minute, Org: 4, OrgFrees: time.Hour,
			DeploymentFrees: 2 * time.Hour,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var limited *agentemail.SendLimited
			require.ErrorAs(t, limits.Within(counted, 2), &limited)
			assert.Equal(t, time.Hour, limited.RetryAfter)
		})
	}
}
