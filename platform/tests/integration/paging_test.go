package integration_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/errorx"
)

// pagesOf reads a list size entries at a time the way its handler
// does: read one past the page, cut, and send the cut's token back,
// until a page answers no token. cursor is the handler's for the list,
// so the walk crosses the store's keyset exactly as a caller does
// (#2957).
func pagesOf[T any](t *testing.T, size int, read func(listfilter.Filter) ([]T, error), cursor func(T) listfilter.Cursor) []T {
	t.Helper()
	p := listfilter.Page{Size: size}
	var out []T
	for range 1000 {
		rows, err := read(p.Filter())
		require.NoError(t, err)
		rows, next := listfilter.Cut(rows, p, cursor)
		out = append(out, rows...)
		if next == nil {
			return out
		}
		p, err = listfilter.ParsePage(nil, next, size)
		require.NoError(t, err)
	}
	t.Fatal("the list never ended")
	return nil
}

// samePage asserts a walk of size entries a page reads what one read
// of the whole list does, in the same order: no entry twice, none
// left out.
func samePage[T any](t *testing.T, size int, read func(listfilter.Filter) ([]T, error), cursor func(T) listfilter.Cursor) {
	t.Helper()
	whole, err := read(listfilter.Filter{})
	require.NoError(t, err)
	require.Greater(t, len(whole), size, "the list spans pages")
	assert.Equal(t, whole, pagesOf(t, size, read, cursor))
}

// TestPaging_NewestFirstListsCrossOneInstantByTheirID records five
// entries of each list ordered by a time and moves them all to one
// instant: pages of two reach every entry once, in the order of one
// read, because a page continues after the last entry's time and id
// and not after its time alone (#2957).
func TestPaging_NewestFirstListsCrossOneInstantByTheirID(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	acme := orgRootGRN("acme")
	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	instant := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)

	t.Run("send events", func(t *testing.T) {
		tx, err := p.Begin(ctx)
		require.NoError(t, err)
		for i := range 5 {
			require.NoError(t, auditpg.RecordSend(ctx, tx, audit.Refused(
				scopedGRN("acme", "bot", fmt.Sprintf("s%d", i)), scopedGRN("acme", "bot", "r"))))
		}
		require.NoError(t, tx.Commit(ctx))
		_, err = p.Exec(ctx, `UPDATE audit_send_events SET recorded_at = $1`, instant)
		require.NoError(t, err)
		events := auditpg.NewEventStore(p)
		samePage(t, 2, func(f listfilter.Filter) ([]audit.RecordedSend, error) { return events.ListSends(ctx, acme, f) },
			func(e audit.RecordedSend) listfilter.Cursor {
				return listfilter.At(e.RecordedAt, strconv.FormatInt(e.ID, 10))
			})
	})

	t.Run("credential events", func(t *testing.T) {
		store := auditpg.NewCredentialStore(p)
		subject := scopedGRN("acme", operator.ServiceType, "field")
		for range 5 {
			require.NoError(t, store.RecordCredential(ctx, audit.CredentialRefused(subject,
				audit.CredentialOperatorCertificate, audit.ActionIssue, errorx.KindInvalidArgument)))
		}
		_, err := p.Exec(ctx, `UPDATE audit_credential_events SET recorded_at = $1`, instant)
		require.NoError(t, err)
		samePage(t, 2, func(f listfilter.Filter) ([]audit.RecordedCredential, error) {
			return store.ListCredentials(ctx, subject, f)
		},
			func(e audit.RecordedCredential) listfilter.Cursor {
				return listfilter.At(e.RecordedAt, strconv.FormatInt(e.ID, 10))
			})
	})

	t.Run("a bot's changes of state", func(t *testing.T) {
		store := botpg.NewExecutionStore(p)
		g, err := bot.NewGRN(acme)
		require.NoError(t, err)
		a, err := bot.New(g, acme)
		require.NoError(t, err)
		require.NoError(t, store.Create(ctx, a))
		for _, state := range []string{"connected", "disconnected", "connected", "disconnected", "connected"} {
			_, err := p.Exec(ctx, `UPDATE bots SET runtime_state = $2 WHERE grn = $1`, g.String(), state)
			require.NoError(t, err)
		}
		_, err = p.Exec(ctx, `UPDATE bot_events SET at = $2 WHERE bot_grn = $1`, g.String(), instant)
		require.NoError(t, err)
		samePage(t, 2, func(f listfilter.Filter) ([]bot.Event, error) { return store.ListEvents(ctx, g, f) },
			func(e bot.Event) listfilter.Cursor { return listfilter.At(e.At, strconv.FormatInt(e.ID, 10)) })
	})
}
