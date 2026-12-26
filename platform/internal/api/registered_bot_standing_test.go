package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// TestRegisteredBotCredential_IsRefusedWhileTheOwnerOrTheBotIsStopped
// holds a registered bot's own credential to ADR-0362 decision 9: the
// owner's suspension and the bot's switch refuse it, and it is taken
// again once they are undone.
func TestRegisteredBotCredential_IsRefusedWhileTheOwnerOrTheBotIsStopped(t *testing.T) {
	for name, stop := range map[string]struct {
		off, on func(*testing.T, *registrationFixture, grn.GRN)
	}{
		"the owner is suspended": {
			off: func(t *testing.T, f *registrationFixture, _ grn.GRN) {
				_, err := f.orgs.SuspendMember(testCtx(t), orgGRNOf(f.slug), userGRNOf("member-sub"), "")
				require.NoError(t, err)
			},
			on: func(t *testing.T, f *registrationFixture, _ grn.GRN) {
				_, err := f.orgs.ResumeMember(testCtx(t), orgGRNOf(f.slug), userGRNOf("member-sub"), "")
				require.NoError(t, err)
			},
		},
		"the owner has left the organization": {
			off: func(t *testing.T, f *registrationFixture, _ grn.GRN) {
				require.NoError(t, f.orgs.RemoveMember(testCtx(t),
					orgGRNOf(f.slug), userGRNOf("member-sub"), org.RoleMember))
			},
		},
		"the bot is switched off": {
			off: func(t *testing.T, f *registrationFixture, bot grn.GRN) {
				_, err := f.switches.SetSwitch(testCtx(t), orgGRNOf(f.slug), bot, true)
				require.NoError(t, err)
			},
			on: func(t *testing.T, f *registrationFixture, bot grn.GRN) {
				_, err := f.switches.SetSwitch(testCtx(t), orgGRNOf(f.slug), bot, false)
				require.NoError(t, err)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRegistrationFixture(t)
			connectTracker(t, f)
			f.server.WithCowork(newBotCowork())
			bot, token := f.activeBot(t)
			g, err := grn.Parse(bot.Grn)
			require.NoError(t, err)
			calls := map[string]struct{ method, path, body string }{
				"connection token": {"POST", f.botPath(bot, "/connections/token"), `{"connection":"absent"}`},
				"mail list":        {"GET", f.botPath(bot, "/mail"), ""},
				"mail reply":       {"POST", f.botPath(bot, "/mail/m1/reply"), `{"body":"x"}`},
				"cowork pages":     {"GET", f.path("/cowork/pages"), ""},
			}
			answers := func() map[string]int {
				got := map[string]int{}
				for call, c := range calls {
					got[call] = f.bearerDo(t, c.method, c.path, c.body, token).Code
				}
				return got
			}
			before := answers()
			for call, code := range before {
				require.NotEqual(t, http.StatusUnauthorized, code, "control: %s takes the credential", call)
			}

			stop.off(t, f, g)
			for call, code := range answers() {
				assert.Equal(t, http.StatusUnauthorized, code, call)
			}

			if stop.on != nil {
				stop.on(t, f, g)
				assert.Equal(t, before, answers())
			}
		})
	}
}
