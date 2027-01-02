package integration_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// handedOver is a send to the address the service took.
func (w *sendWorld) handedOver(to string) agentemail.Send {
	w.t.Helper()
	got := w.sent(w.making(to))
	require.NoError(w.t, w.sends.Settle(context.Background(), w.a, got.Key, agentemail.SendSent, "service-"+got.Key.String()))
	return got
}

func (w *sendWorld) came(s agentemail.Send, kind agentemail.ReturnKind, addresses ...string) bool {
	w.t.Helper()
	taken, err := w.sends.TakeReturn(context.Background(),
		agentemail.Return{Keys: []uuid.UUID{s.Key}, Kind: kind, Addresses: addresses})
	require.NoError(w.t, err)
	return taken
}

func TestAgentEmailReturns_KeepsAnAddressThatCameBackFromBeingWrittenTo(t *testing.T) {
	w := newSendWorld(t, roomy)
	s := w.handedOver("kim@elsewhere.test")

	assert.False(t, w.came(s, agentemail.ReturnBounce, "nobody@elsewhere.test"), "the send did not go there")
	assert.Zero(t, w.count(`email_returns`))
	taken, err := w.sends.TakeReturn(t.Context(), agentemail.Return{
		Keys: []uuid.UUID{uuid.New()}, ServiceID: "another", Kind: agentemail.ReturnBounce,
		Addresses: []string{"kim@elsewhere.test"},
	})
	require.NoError(t, err)
	assert.False(t, taken, "nothing of that name was sent")

	taken, err = w.sends.TakeReturn(t.Context(), agentemail.Return{
		ServiceID: "service-" + s.Key.String(), Kind: agentemail.ReturnBounce, Addresses: []string{"Kim@Elsewhere.test"},
	})
	require.NoError(t, err)
	assert.True(t, taken, "the service's own ID names it too")
	assert.Equal(t, 1, w.count(`email_sends WHERE state = 'returned'`))
	assert.Equal(t, 1, w.count(`email_send_addresses WHERE returned = 'bounce'`))
	_, _, err = w.ask(w.making("kim@elsewhere.test"))
	assert.ErrorIs(t, err, agentemail.ErrRecipientReturned)

	require.NoError(t, w.sends.RemoveReturn(t.Context(), w.a, "KIM@elsewhere.test"))
	require.NoError(t, w.sends.RemoveReturn(t.Context(), w.a, "kim@elsewhere.test"), "what is not there is gone already")
	again := w.handedOver("kim@elsewhere.test")

	assert.True(t, w.came(again, agentemail.ReturnComplaint, "kim@elsewhere.test"))
	w.came(again, agentemail.ReturnBounce, "kim@elsewhere.test")
	assert.Equal(t, 1, w.count(`email_returns WHERE kind = 'complaint'`), "a bounce does not make less of a report")
	assert.ErrorIs(t, w.sends.RemoveReturn(t.Context(), w.a, "kim@elsewhere.test"), agentemail.ErrRecipientReported)
	assert.Equal(t, 1, w.count(`inbox_rows WHERE kind = 'event' AND of_type = 'email_send' AND owner_grn = '`+w.ada.String()+`'`),
		"an administrator is told of a report")
}

func TestAgentEmailReturns_SettlesAnUnclearSendAndHasOneStillGoingToldAgain(t *testing.T) {
	w := newSendWorld(t, roomy)
	s := w.sent(w.making("kim@elsewhere.test"))

	_, err := w.sends.TakeReturn(t.Context(), agentemail.Return{
		Keys: []uuid.UUID{s.Key}, Kind: agentemail.ReturnBounce, Addresses: []string{"kim@elsewhere.test"},
	})
	assert.ErrorIs(t, err, agentemail.ErrStillSending)
	assert.Zero(t, w.count(`email_returns`))

	require.NoError(t, w.sends.Settle(t.Context(), w.a, s.Key, agentemail.SendUnclear, ""))
	require.Equal(t, 1, w.count(`inbox_rows WHERE kind = 'request'`))
	assert.True(t, w.came(s, agentemail.ReturnBounce, "kim@elsewhere.test"))
	assert.Equal(t, 1, w.count(`email_sends WHERE state = 'returned'`))
	assert.Zero(t, w.count(`inbox_rows WHERE kind = 'request'`), "there is nothing left to answer")
}

func TestAgentEmailReturns_StopsAnOrganizationAtEitherCount(t *testing.T) {
	for name, of := range map[string]struct {
		kind agentemail.ReturnKind
		at   int
	}{
		"bounces": {agentemail.ReturnBounce, stopAt.Returns},
		"reports": {agentemail.ReturnComplaint, stopAt.Reports},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSendWorld(t, roomy)
			stops := func() int { return w.count(`org_changes WHERE event = 'email.stopped' AND actor_kind = 'garam'`) }
			for n := range of.at {
				to := fmt.Sprintf("p%d@elsewhere.test", n)
				s := w.handedOver(to)
				require.Zero(t, stops(), "not before the %d", of.at)
				require.True(t, w.came(s, of.kind, to))
			}
			assert.Equal(t, 1, stops())
			_, _, err := w.ask(w.making("more@elsewhere.test"))
			assert.ErrorIs(t, err, agentemail.ErrSendingStopped)
			status, err := w.sends.Status(t.Context(), w.a)
			require.NoError(t, err)
			assert.True(t, status.Stopped)

			require.NoError(t, w.sends.Resume(t.Context(), w.a))
			require.NoError(t, w.sends.Resume(t.Context(), w.a))
			assert.Equal(t, 1, w.count(`org_changes WHERE event = 'email.resumed'`), "only what changes is recorded")
			status, err = w.sends.Status(t.Context(), w.a)
			require.NoError(t, err)
			assert.False(t, status.Stopped)
			assert.Zero(t, status.Returns+status.Reports, "what stopped it does not count again")
			w.clock = w.clock.Add(1)
			s := w.handedOver("after@elsewhere.test")
			require.True(t, w.came(s, agentemail.ReturnBounce, "after@elsewhere.test"))
			assert.Equal(t, 1, stops())

			require.NoError(t, w.sends.Stop(t.Context(), w.a))
			require.NoError(t, w.sends.Stop(t.Context(), w.a))
			assert.Equal(t, 2, w.count(`org_changes WHERE event = 'email.stopped'`))
		})
	}
}

func TestAgentEmailReturns_AnswersNoOrganizationThereIsNoneOf(t *testing.T) {
	w := newSendWorld(t, roomy)
	none, err := grn.Parse("grn:root/iam/org/nobody")
	require.NoError(t, err)
	for _, got := range []error{
		w.sends.Stop(t.Context(), none), w.sends.Resume(t.Context(), none),
		func() error { _, err := w.sends.Status(t.Context(), none); return err }(),
	} {
		assert.Equal(t, errorx.KindNotFound, errorx.KindOf(got), got)
	}
}

func TestAgentEmailReturns_CountsEachNoticeOnceAndNothingTheServiceDidNotTry(t *testing.T) {
	w := newSendWorld(t, roomy)
	stops := func() int { return w.count(`org_changes WHERE event = 'email.stopped'`) }
	notice := func(s agentemail.Send, r agentemail.Return) {
		t.Helper()
		r.Keys = []uuid.UUID{s.Key}
		_, err := w.sends.TakeReturn(t.Context(), r)
		require.NoError(t, err)
	}

	// One report that names two addresses is one report, and a guess.
	two := w.making("one@elsewhere.test", "two@elsewhere.test")
	both := w.sent(two)
	require.NoError(t, w.sends.Settle(t.Context(), w.a, both.Key, agentemail.SendSent, "service-two"))
	report := agentemail.Return{Kind: agentemail.ReturnComplaint, Report: "f-1", Estimated: true,
		Addresses: []string{"one@elsewhere.test", "two@elsewhere.test"}}
	notice(both, report)
	notice(both, report)
	assert.Zero(t, stops())
	require.NoError(t, w.sends.RemoveReturn(t.Context(), w.a, "one@elsewhere.test"), "a guess is taken off")

	// What the service did not try counts towards no stop.
	for n := range stopAt.Returns + 1 {
		to := fmt.Sprintf("s%d@elsewhere.test", n)
		notice(w.handedOver(to), agentemail.Return{Kind: agentemail.ReturnBounce, Suppressed: true, Addresses: []string{to}})
	}
	assert.Zero(t, stops())
	assert.Equal(t, stopAt.Returns+1, w.count(`email_send_addresses WHERE returned = 'suppressed'`))
	require.NoError(t, w.sends.RemoveReturn(t.Context(), w.a, "s0@elsewhere.test"))

	notice(w.handedOver("three@elsewhere.test"), agentemail.Return{
		Kind: agentemail.ReturnComplaint, Report: "f-2", Addresses: []string{"three@elsewhere.test"},
	})
	assert.Equal(t, 1, stops(), "the second report")
	assert.Equal(t, 1, w.count(`inbox_rows WHERE of_type = 'email_stop' AND kind = 'event'
		AND owner_grn = '`+w.ada.String()+`'`))
	page, err := w.inboxOf().Inbox(t.Context(), w.a, task.InboxListing{Who: w.ada.String(), Max: 10, PerTask: 10})
	require.NoError(t, err)
	require.Len(t, page.Groups, 1)
	require.Len(t, page.Groups[0].Rows, 1)
	// The page after this one is asked for by the ID the link ends in.
	of := page.Groups[0].Rows[0].OfID
	assert.Equal(t, "grn:acme/iam/email-stop/"+of, page.Groups[0].Link)
	assert.Equal(t, of, page.Groups[0].Key())
	assert.Equal(t, task.OfCompany, page.Groups[0].Rows[0].OfType)
	require.NotNil(t, page.Groups[0].Rows[0].Company)
	assert.Equal(t, "email_stopped", page.Groups[0].Rows[0].Company.What)
	assert.Equal(t, 1, page.Unread)
}
