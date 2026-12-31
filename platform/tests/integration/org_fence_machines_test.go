package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam/lib/grn"
)

// overtakenTokens has something happen before a registration token is
// issued.
type overtakenTokens struct {
	app.CredentialStore
	of *fencedOrg
}

func (o overtakenTokens) IssueRegistrationToken(ctx context.Context, g grn.GRN, hash string, ttl time.Duration) (time.Time, error) {
	if o.of.beforeToken != nil {
		o.of.beforeToken()
	}
	return o.CredentialStore.IssueRegistrationToken(ctx, g, hash, ttl)
}

// An instance is made, the policy service is waited for, and a token is
// issued. Who is suspended between the two gets none.
func TestOrgFence_NoTokenIsIssuedToWhoWasSuspendedAfterTheInstanceWasMade(t *testing.T) {
	const route = "POST /v1/orgs/{org}/installations/{installation}/instances"
	for name, suspended := range map[string]bool{"an administrator": false, "one who is suspended": true} {
		t.Run(name, func(t *testing.T) {
			w := newFencedOrg(t)
			before := countRows(t, w.pool, `SELECT count(*) FROM instance_registration_tokens`)
			w.beforeToken = func() {
				if suspended {
					_, err := w.store.SuspendMember(context.Background(), w.org, w.admin, "")
					require.NoError(t, err)
					w.carry(t)
				}
			}
			status, body := w.send(t, route, w.adminOnes)
			tokens := countRows(t, w.pool, `SELECT count(*) FROM instance_registration_tokens`) - before
			if !suspended {
				assert.Equal(t, http.StatusCreated, status, body)
				assert.Equal(t, 1, tokens)
				return
			}
			assert.Equal(t, http.StatusConflict, status, body)
			assert.Contains(t, body, `"org.busy"`)
			assert.Zero(t, tokens)
			assert.Zero(t, w.counted(t, orgfence.RerunsMetric), "an instance was made twice")
		})
	}
}

// Uninstalling an app has the policy service take its permits first, and
// an app its installations'. Who lost the right meanwhile deletes
// nothing more.
func TestOrgFence_NothingIsDeletedByWhoLostTheRightWhileThePermitsWent(t *testing.T) {
	for route, table := range map[string]string{
		"DELETE /v1/orgs/{org}/installations/{installation}": "installations",
		"DELETE /v1/orgs/{org}/apps/{app}":                   "installations",
	} {
		t.Run(route, func(t *testing.T) {
			w := newFencedOrg(t)
			before := countRows(t, w.pool, `SELECT count(*) FROM `+table)
			w.relayed.then = func(write int) {
				if write == 1 {
					_, err := w.store.SetMemberRole(context.Background(), w.org, w.admin, org.RoleMember, "")
					require.NoError(t, err)
					w.carry(t)
				}
			}
			status, body := w.send(t, route, w.adminOnes)
			assert.Equal(t, http.StatusConflict, status, body)
			assert.Contains(t, body, `"org.busy"`)
			assert.Equal(t, before, countRows(t, w.pool, `SELECT count(*) FROM `+table))

			control := newFencedOrg(t)
			status, body = control.send(t, route, control.adminOnes)
			assert.Less(t, status, 300, body)
			assert.Less(t, countRows(t, control.pool, `SELECT count(*) FROM `+table), before)
		})
	}
}

// A request that is run again is one of the keys an operator may be
// issued in a while.
func TestOrgFence_AKeyIsCountedOnce(t *testing.T) {
	const route = "POST /v1/orgs/{org}/operators/{operator}/keys"
	w := newFencedOrg(t)
	for i := range operator.KeyIssuancesPerOperator {
		w.decisions.asked = 0
		w.decisions.then = func(asked int) {
			if asked == 1 {
				w.writePolicy(t)
			}
		}
		status, body := w.send(t, route, w.adminOnes)
		// Of planned ones an operator holds two at a time.
		require.Contains(t, []int{http.StatusCreated, http.StatusConflict}, status, "%d: %s", i, body)
	}
	assert.InEpsilon(t, float64(operator.KeyIssuancesPerOperator), w.counted(t, orgfence.RerunsMetric), 0.01)
	status, body := w.send(t, route, w.adminOnes)
	assert.Equal(t, http.StatusTooManyRequests, status, body)
}

// Whoever may not delegate is refused before the operator is waited for.
func TestOrgFence_AnOperatorsChangeIsToldToWhoMayDelegateAlone(t *testing.T) {
	const route = "PUT /v1/orgs/{org}/operators/{operator}/delegation"
	w := newFencedOrg(t)
	execSQL(t, w.pool, `UPDATE operator_delegations SET ended_at = ended_at WHERE operator_grn = $1`, w.hosted.String())
	require.NotEmpty(t, outboxMarks(t, w.pool))
	status, body := w.send(t, route, w.session(t, w.apart))
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.send(t, route, w.ownerCookie)
	assert.Equal(t, http.StatusConflict, status, body)
}
