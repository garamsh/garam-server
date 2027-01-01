package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam/lib/errorx"
)

// spoilKeys has no space key of the database open.
func spoilKeys(t *testing.T, w registrationWorld) {
	t.Helper()
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET wrapped = left(wrapped, -8) || 'AAAAAAA='`)
}

// TestTeamMailSealing_AMixOfPlainAndSealedMailReadsAsOne follows a
// team's mail, its answers to a person and to a bot, and what garam
// answers once the team is deleted.
func TestTeamMailSealing_AMixOfPlainAndSealedMailReadsAsOne(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "sealteam")
	docs := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.names(w.team, w.sender.String())
	page := listfilter.Filter{Limit: 10}
	answers := func(read func() ([]teammail.Answer, error)) []string {
		t.Helper()
		got, err := read()
		require.NoError(t, err)
		out := []string{}
		for _, a := range got {
			out = append(out, a.Body)
		}
		return out
	}
	toCy := func() []string {
		t.Helper()
		return answers(func() ([]teammail.Answer, error) { return w.mail.Replies(ctx, w.cy, page) })
	}
	toBot := func() []string {
		t.Helper()
		return answers(func() ([]teammail.Answer, error) { return w.mail.AnswersWaiting(ctx, w.org, w.second, page) })
	}
	round := func(form string) {
		t.Helper()
		piece, _, err := w.send(w.cy, w.team, secret+" asks "+form)
		require.NoError(t, err)
		assert.Equal(t, secret+" asks "+form, piece.Body)
		require.NoError(t, w.answer(w.sender, piece.ID, secret+" says "+form))
		require.NoError(t, w.answer(w.sender, w.sent(w.second, w.team, secret+" of a bot "+form), secret+" to a bot "+form))
		w.sent(w.cy, w.team, secret+" waits "+form)
	}
	round("one")
	reads := func(waits, cy, bot []string) {
		t.Helper()
		assert.Equal(t, waits, w.reads(w.sender))
		assert.Equal(t, cy, toCy())
		assert.Equal(t, bot, toBot())
	}
	one := []string{secret + " waits one"}
	assert.Empty(t, found(t, w.pool, secret))
	reads(one, []string{secret + " says one"}, []string{secret + " to a bot one"})
	require.NoError(t, docs.Unseal(ctx))
	assert.Equal(t, []string{"team_mail"}, found(t, w.pool, secret))
	reads(one, []string{secret + " says one"}, []string{secret + " to a bot one"})
	round("two")
	assert.Equal(t, 5, underVersion(t, w.pool, "team_mail", 0))
	all := func() {
		t.Helper()
		reads([]string{secret + " waits one", secret + " waits two"},
			[]string{secret + " says two", secret + " says one"}, []string{secret + " to a bot one", secret + " to a bot two"})
	}
	all()
	require.NoError(t, docs.Seal(ctx))
	assert.Empty(t, found(t, w.pool, secret))
	all()

	require.NoError(t, w.orgs.DeleteGroup(ctx, w.team))
	assert.Len(t, toCy(), 4)
	assert.Contains(t, toCy()[0], "was deleted")
	assert.Zero(t, underVersion(t, w.pool, "team_mail", 0), "what garam says is sealed too")
}

// TestTeamMailSealing_OneThatDoesNotOpenHoldsBackNoOther reads a team's
// mail with a broken piece in it, which is read as empty and answered.
func TestTeamMailSealing_OneThatDoesNotOpenHoldsBackNoOther(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "sealtmbroken")
	broken := w.sent(w.cy, w.team, "broken")
	w.sent(w.cy, w.team, "whole")
	breakMail(t, w.registrationWorld, "team_mail", broken)
	assert.Equal(t, []string{"", "whole"}, w.reads(w.admin))
	require.NoError(t, w.answer(w.admin, broken, "say it again"))
	replies, err := w.mail.Replies(ctx, w.cy, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, replies, 1)
	assert.Equal(t, "say it again", replies[0].Body)
}

// TestTeamMailSealing_WithoutItsKeyNothingIsStoredOrDeleted works under
// a root key that opens nothing: a team mail waits for stays, and so
// does the mail.
func TestTeamMailSealing_WithoutItsKeyNothingIsStoredOrDeleted(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "sealtmnokey")
	id := w.sent(w.cy, w.team, "waits")
	spoilKeys(t, w.registrationWorld)
	w.mail = teammail.NewService(teammailpg.New(w.pool, keySpace(t, w.pool)))
	for name, do := range map[string]func() error{
		"send":   func() error { _, _, err := w.send(w.cy, w.team, "more"); return err },
		"answer": func() error { return w.answer(w.admin, id, "more") },
		"take":   func() error { return w.take(w.admin, id) },
		"read": func() error {
			_, err := w.mail.Received(ctx, w.org, w.admin.String(), teammail.MaxPage, listfilter.Cursor{}, w.ask)
			return err
		},
		"delete": func() error { return orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)).DeleteGroup(ctx, w.team) },
	} {
		err := do()
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", name, err)
	}
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM team_mail WHERE holder_grn IS NULL AND answered_at IS NULL`))
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM groups WHERE grn = $1`, w.team.String()))
}

// TestOrgMailSealing_ASubjectAndABodyAreEachKeptInTheirPlace reads an
// organization's mail, and its subject among the events, sealed and
// written back. A subject and a body that changed places do not open.
func TestOrgMailSealing_ASubjectAndABodyAreEachKeptInTheirPlace(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "sealorgmail")
	docs := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	store := orgeventpg.New(w.pool, keySpace(t, w.pool))
	read := func(from *orgeventpg.Store) (subjects, bodies, told []string) {
		t.Helper()
		mail, err := from.MailOf(ctx, w.sender, orgevent.From{}, listfilter.Filter{Limit: 10})
		require.NoError(t, err)
		for _, m := range mail {
			subjects, bodies = append(subjects, m.Subject), append(bodies, m.Body)
		}
		events, err := from.Events(ctx, w.org, listfilter.Filter{Limit: 10})
		require.NoError(t, err)
		for _, e := range events {
			if e.Kind == orgevent.MailSent {
				told = append(told, e.Detail)
				continue
			}
			assert.Equal(t, "member", e.Detail, "what is no mail reads as it is")
		}
		return subjects, bodies, told
	}
	send := func(form string) string {
		t.Helper()
		sent, err := store.SendMail(ctx, w.org, w.owner, secret+" subject "+form, secret+" body "+form)
		require.NoError(t, err)
		assert.Equal(t, []string{secret + " subject " + form, secret + " body " + form}, []string{sent.Subject, sent.Body})
		return sent.ID
	}
	send("one")
	assert.Empty(t, found(t, w.pool, secret))
	require.NoError(t, docs.Unseal(ctx))
	assert.Equal(t, []string{"org_mail"}, found(t, w.pool, secret))
	two := send("two")
	whole := func() {
		t.Helper()
		subjects, bodies, told := read(store)
		assert.Equal(t, []string{secret + " subject two", secret + " subject one"}, subjects)
		assert.Equal(t, []string{secret + " body two", secret + " body one"}, bodies)
		assert.Equal(t, subjects, told)
	}
	assert.Equal(t, 1, underVersion(t, w.pool, "org_mail", 0))
	whole()
	require.NoError(t, docs.Seal(ctx))
	assert.Empty(t, found(t, w.pool, secret))
	whole()

	execSQL(t, w.pool, `UPDATE org_mail SET subject_sealed = body_sealed, body_sealed = subject_sealed WHERE id = $1`, two)
	subjects, bodies, told := read(store)
	assert.Equal(t, []string{"", secret + " subject one"}, subjects)
	assert.Equal(t, []string{"", secret + " body one"}, bodies)
	assert.Equal(t, subjects, told)

	spoilKeys(t, w)
	elsewhere := orgeventpg.New(w.pool, keySpace(t, w.pool))
	for name, do := range map[string]func() error{
		"send": func() error { _, err := elsewhere.SendMail(ctx, w.org, w.owner, "more", "more"); return err },
		"read": func() error {
			_, err := elsewhere.MailOf(ctx, w.sender, orgevent.From{}, listfilter.Filter{Limit: 10})
			return err
		},
		"events": func() error { _, err := elsewhere.Events(ctx, w.org, listfilter.Filter{Limit: 10}); return err },
	} {
		err := do()
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", name, err)
	}
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM org_mail`))
}
