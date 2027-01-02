//go:build policyservice

package integration_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// mig325Asked is a question of the migration's test, and so the key of
// its answer.
type mig325Asked struct {
	who, page, action string
	whole             bool
}

// allowed asks the policy service for everybody, every page and every
// action, and answers what it allows.
func (w *mig325World) allowed(t *testing.T, rp *realPolicy) map[mig325Asked]bool {
	t.Helper()
	var keys []mig325Asked
	var asked []policydecision.Question
	for _, org := range w.orgs {
		for _, page := range w.pages[org.Identifier] {
			for _, who := range append(slices.Clone(mig325People), "bot/helper", "bot/stray") {
				for _, action := range []string{"document.read", "document.comment", "document.write", "document.manage"} {
					for _, whole := range []bool{false, true} {
						q := policydecision.Question{
							Subject: mig325Who(org, who), Action: "iam:" + action,
							Resource: grn.New(org.Identifier, "document", page.id), Probe: true, Current: true,
						}
						if whole {
							q.Context = policydecision.WholePage()
						}
						asked = append(asked, q)
						keys = append(keys, mig325Asked{who: who, page: page.id, action: action, whole: whole})
					}
				}
			}
		}
	}
	const batch = 500
	out := map[mig325Asked]bool{}
	var mu sync.Mutex
	var all sync.WaitGroup
	slots := make(chan struct{}, 4)
	for from := 0; from < len(asked); from += batch {
		to := min(from+batch, len(asked))
		all.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			said, err := rp.asked.Evaluations(context.Background(), asked[from:to])
			mu.Lock()
			defer mu.Unlock()
			if !assert.NoError(t, err) {
				return
			}
			for i, d := range said {
				if d.Allowed {
					out[keys[from+i]] = true
				}
			}
		})
	}
	all.Wait()
	require.False(t, t.Failed())
	return out
}

// TestMigration000325_NobodyGainsAPage holds what the migration promises
// (ADR-0507 decision 21): asked of the policy service, nobody may do on a
// page after it what they could not before, and neither at any moment of
// the feed in between, however it is cut.
func TestMigration000325_NobodyGainsAPage(t *testing.T) {
	w := at324(t, "policy")
	// The feed of this build reads who wrote a page. Nobody did before.
	execSQL(t, w.pool, `ALTER FUNCTION policy_entity_state(text, text) RENAME TO policy_entity_state_before`)
	execSQL(t, w.pool, `CREATE FUNCTION policy_entity_state(p_type text, p_id text)
		RETURNS TABLE(org text, members text, parent_types text[], parent_ids text[], operations text[], author text)
		LANGUAGE sql STABLE AS $$ SELECT b.*, NULL::text FROM policy_entity_state_before(p_type, p_id) b $$`)
	rp := startRealPolicy(t, w.pool)
	rp.deliver(t)
	before := w.allowed(t, rp)
	require.NotEmpty(t, before)

	require.NoError(t, w.m.Migrate(325))
	passes := 0
	for {
		result, err := rp.store.Deliver(t.Context(), 220, rp.sender)
		require.NoError(t, err)
		require.Empty(t, result.Refused)
		if len(outboxMarks(t, w.pool)) == 0 {
			break
		}
		passes++
		w.gainsNobody(t, before, w.allowed(t, rp))
	}
	assert.Greater(t, passes, 5, "control: the feed was cut")

	after := w.allowed(t, rp)
	w.gainsNobody(t, before, after)
	lost := map[string]int{}
	for asked := range before {
		if !after[asked] {
			lost[asked.who]++
		}
	}
	assert.Empty(t, lost, "and nobody loses what they held")
}

func (w *mig325World) gainsNobody(t *testing.T, before, now map[mig325Asked]bool) {
	t.Helper()
	of := map[string]string{}
	for _, org := range w.orgs {
		under := map[string]string{}
		for _, page := range w.pages[org.Identifier] {
			under[page.id] = under[page.above] + " / " + page.kind.name
			of[page.id] = org.Identifier + under[page.id]
		}
	}
	gained := map[string]bool{}
	for asked := range now {
		if !before[asked] {
			gained[asked.who+" "+asked.action+of[asked.page]] = true
		}
	}
	require.Empty(t, gained)
}
