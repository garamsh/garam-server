package integration_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// registrationWorld is an organization with the owner of a bot, a
// member who writes to it and one who does not.
type registrationWorld struct {
	users         *userpg.Store
	orgs          *orgpg.Store
	store         registration.Store
	pool          *pgxpool.Pool
	org           grn.GRN
	owner, sender grn.GRN
}

// soulOf is what the bot g is told.
func soulOf(t testing.TB, s registration.Store, g grn.GRN) string {
	t.Helper()
	soul, err := s.Soul(context.Background(), g)
	require.NoError(t, err)
	return soul.Text
}

func newRegistrationWorld(t testing.TB, name string) registrationWorld {
	t.Helper()
	return registrationWorldIn(t, pool(t), name)
}

// registrationWorldIn is newRegistrationWorld beside what p holds
// already.
func registrationWorldIn(t testing.TB, p *pgxpool.Pool, name string) registrationWorld {
	t.Helper()
	ctx := context.Background()
	w := registrationWorldOver(t, p, grnOf("org", name), grnOf("user", name+"-owner"))
	w.sender = grnOf("user", name+"-sender")
	users, orgs := w.users, w.orgs
	require.NoError(t, users.Create(ctx, user.New(w.owner, "Ada")))
	require.NoError(t, users.Create(ctx, user.New(w.sender, "Bob")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(w.org, name)))
	// One made before tasks moved, whose pages are its tasks.
	_, err := p.Exec(ctx, `DELETE FROM task_moving WHERE org_grn = $1`, w.org.String())
	require.NoError(t, err)
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(w.org, w.owner, org.RoleMember)))
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(w.org, w.sender, org.RoleMember)))
	return w
}

// registrationWorldOver is the world of an organization and its owner
// that p holds already.
func registrationWorldOver(t testing.TB, p *pgxpool.Pool, org, owner grn.GRN) registrationWorld {
	t.Helper()
	return registrationWorld{
		users: userpg.New(p), orgs: orgpg.New(p).WithKeys(keySpace(t, p)), store: registrationpg.New(p, keySpace(t, p)), pool: p,
		org: org, owner: owner,
	}
}

var offer = registration.Offer{
	Name: "Reviewer", Soul: "Reads pull requests.", Isolation: registration.IsolationOnThisPC,
}

// TestRegistrationStore_TheHandshakeHoldsAgainstTheSchema holds #2501
// against the schema: only a member applies, an offer waits until it is
// accepted for the SOUL that was read, mail reaches only an active
// registration, ending keeps the record and its mail, and
// a person who leaves the organization ends their registrations.
func TestRegistrationStore_TheHandshakeHoldsAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "reghand")
	outsider := grnOf("user", "reghand-outsider")
	require.NoError(t, w.users.Create(ctx, user.New(outsider, "Eve")))
	_, err := w.store.Request(ctx, w.org, outsider, offer)
	assert.ErrorIs(t, err, registration.ErrMemberNotFound, "only a member applies")

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	assert.Equal(t, registration.StateRequested, b.State)
	assert.Equal(t, registration.IsolationOnThisPC, b.Isolation)
	assert.Equal(t, 1, b.SoulVersion)
	assert.Equal(t, "Ada", b.OwnerName)
	assert.Equal(t, "Reads pull requests.", soulOf(t, w.store, b.GRN))

	_, err = w.store.Send(ctx, b.GRN, w.sender, "too early")
	assert.ErrorIs(t, err, registration.ErrNotActive)
	_, err = w.store.ReviseSoul(ctx, registration.NewBotGRN(w.org, "reg-missing"), "not there")
	assert.ErrorIs(t, err, registration.ErrBotNotFound, "a registration that is not there is not found")
	revised, err := w.store.ReviseSoul(ctx, b.GRN, "Reads and answers.")
	require.NoError(t, err)
	assert.Equal(t, 2, revised.SoulVersion)
	_, err = w.store.Approve(ctx, b.GRN, 1)
	assert.ErrorIs(t, err, registration.ErrSoulChanged, "the version that was read is what is accepted")
	active, err := w.store.Approve(ctx, b.GRN, 2)
	require.NoError(t, err)
	assert.Equal(t, registration.StateActive, active.State)
	assert.False(t, active.DecidedAt.IsZero())
	_, err = w.store.Approve(ctx, b.GRN, 2)
	assert.ErrorIs(t, err, registration.ErrWrongState, "accepted once")
	_, err = w.store.ReviseSoul(ctx, b.GRN, "late")
	assert.ErrorIs(t, err, registration.ErrWrongState)

	iso, err := w.store.SetIsolation(ctx, b.GRN, registration.IsolationIsolated)
	require.NoError(t, err)
	assert.Equal(t, registration.IsolationIsolated, iso.Isolation)

	assert.Nil(t, iso.AI, "nothing told which AI runs it")
	told, err := w.store.SetAI(ctx, b.GRN, registration.AI{Engine: "claude-code", Company: "Anthropic", Model: "claude-opus-5-5"})
	require.NoError(t, err)
	require.NotNil(t, told.AI)
	assert.Equal(t, registration.AI{Engine: "claude-code", Company: "Anthropic", Model: "claude-opus-5-5"}, told.AI.AI)
	assert.False(t, told.AI.At.IsZero())
	told, err = w.store.SetAI(ctx, b.GRN, registration.AI{Engine: "codex"})
	require.NoError(t, err)
	assert.Equal(t, registration.AI{Engine: "codex"}, told.AI.AI, "what is not told replaces what was")

	m, err := w.store.Send(ctx, b.GRN, w.sender, "hello")
	require.NoError(t, err)
	waiting, err := w.store.Waiting(ctx, b.GRN, listfilter.Filter{Limit: registration.MaxMail})
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	reply, err := w.store.Reply(ctx, b.GRN, m.ID, "hi back")
	require.NoError(t, err)
	assert.Equal(t, m.ID, reply.InReplyTo)
	replies, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, replies, 1)
	require.NoError(t, w.store.Take(ctx, b.GRN, m.ID))
	require.NoError(t, w.store.Take(ctx, b.GRN, m.ID), "taking twice changes nothing")

	listed, err := w.store.ListActive(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, registration.IsolationIsolated, listed[0].Isolation)

	require.NoError(t, w.store.End(ctx, b.GRN))
	require.NoError(t, w.store.End(ctx, b.GRN), "ending twice changes nothing")
	kept, err := w.store.Get(ctx, b.GRN)
	require.NoError(t, err, "the record stays")
	assert.Equal(t, registration.StateEnded, kept.State)
	assert.False(t, kept.EndedAt.IsZero())
	listed, err = w.store.ListActive(ctx, w.org)
	require.NoError(t, err)
	assert.Empty(t, listed)
	_, err = w.store.SetAI(ctx, b.GRN, registration.AI{Engine: "codex"})
	assert.ErrorIs(t, err, registration.ErrWrongState, "an ended registration takes no AI")
	_, err = w.store.Send(ctx, b.GRN, w.sender, "after the end")
	assert.ErrorIs(t, err, registration.ErrNotActive)
	replies, err = w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, replies, "after the end nobody reads the mail, which stays with the organization")
	_, err = w.store.Send(ctx, registration.NewBotGRN(w.org, "reg-missing"), w.sender, "x")
	assert.ErrorIs(t, err, registration.ErrBotNotFound)

	all, err := w.store.ListAll(ctx, w.org)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, org.RoleMember))
	all, err = w.store.ListAll(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, all, 1, "leaving the organization ends a registration and does not take it")
	assert.Equal(t, registration.StateEnded, all[0].State)
}

// TestRegistrationStore_HoldsItsLimits holds what keeps one member from
// filling the tables: more registrations than a member may hold open or
// in all, a mailbox past what a bot may leave untaken, a second reply
// to one piece of mail, and replies read in pages.
func TestRegistrationStore_HoldsItsLimits(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "reglim")

	var first registration.Bot
	for i := 0; i < registration.MaxOpen; i++ {
		b, err := w.store.Request(ctx, w.org, w.owner, offer)
		require.NoError(t, err)
		if i == 0 {
			first = b
		}
	}
	_, err := w.store.Request(ctx, w.org, w.owner, offer)
	assert.ErrorIs(t, err, registration.ErrTooManyRegistrations)
	require.NoError(t, w.store.End(ctx, first.GRN))
	_, err = w.store.Request(ctx, w.org, w.owner, offer)
	assert.NoError(t, err, "ending makes room among the open ones")

	mailer, err := w.store.Request(ctx, w.org, w.sender, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, mailer.GRN, 1)
	require.NoError(t, err)
	var firstMail registration.Mail
	for i := 0; i < registration.MaxWaiting; i++ {
		m, err := w.store.Send(ctx, mailer.GRN, w.owner, "m"+strconv.Itoa(i))
		require.NoError(t, err)
		if i == 0 {
			firstMail = m
		}
	}
	_, err = w.store.Send(ctx, mailer.GRN, w.owner, "one too many")
	assert.ErrorIs(t, err, registration.ErrMailboxFull)
	require.NoError(t, w.store.Take(ctx, mailer.GRN, firstMail.ID))
	_, err = w.store.Send(ctx, mailer.GRN, w.owner, "room again")
	assert.NoError(t, err, "taking mail makes room")

	_, err = w.store.Reply(ctx, mailer.GRN, firstMail.ID, "one")
	require.NoError(t, err)
	_, err = w.store.Reply(ctx, mailer.GRN, firstMail.ID, "two")
	assert.ErrorIs(t, err, registration.ErrAnswered, "mail is answered once")
	newest, err := w.store.Replies(ctx, w.owner, listfilter.Filter{Limit: 1})
	require.NoError(t, err)
	require.Len(t, newest, 1)
	older, err := w.store.Replies(ctx, w.owner, listfilter.Filter{After: listfilter.At(newest[0].CreatedAt, newest[0].ID)})
	require.NoError(t, err)
	assert.Empty(t, older, "a page after the oldest reply holds none")
}

// TestRegistrationStore_ChangeOfPlaceAndWhoReadsReplies holds against
// the schema that a change of isolation reaches the administrators as
// a change: while requested it raises the version they must name, and
// once active it is stamped; and that replies are read only by a
// current member while the registration is active.
func TestRegistrationStore_ChangeOfPlaceAndWhoReadsReplies(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "regplace")

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	b, err = w.store.SetIsolation(ctx, b.GRN, registration.IsolationIsolated)
	require.NoError(t, err)
	assert.Equal(t, 2, b.SoulVersion, "a change while requested is a new thing to read")
	assert.True(t, b.PlaceChangedAt.IsZero())
	b, err = w.store.SetIsolation(ctx, b.GRN, registration.IsolationIsolated)
	require.NoError(t, err)
	assert.Equal(t, 2, b.SoulVersion, "the same isolation is no change")
	_, err = w.store.Approve(ctx, b.GRN, 1)
	assert.ErrorIs(t, err, registration.ErrSoulChanged)
	b, err = w.store.Approve(ctx, b.GRN, 2)
	require.NoError(t, err)

	b, err = w.store.SetIsolation(ctx, b.GRN, registration.IsolationIsolated)
	require.NoError(t, err)
	assert.True(t, b.PlaceChangedAt.IsZero(), "the same isolation is no change")
	b, err = w.store.SetIsolation(ctx, b.GRN, registration.IsolationOnThisPC)
	require.NoError(t, err)
	assert.False(t, b.PlaceChangedAt.IsZero(), "an active bot's change is recorded")
	assert.Equal(t, registration.StateActive, b.State, "and nothing asks again")
	assert.Equal(t, 2, b.SoulVersion)
	_, err = w.store.SetIsolation(ctx, registration.NewBotGRN(w.org, "reg-missing"), registration.IsolationIsolated)
	assert.ErrorIs(t, err, registration.ErrBotNotFound, "a registration that is not there is not found")

	m, err := w.store.Send(ctx, b.GRN, w.sender, "hi")
	require.NoError(t, err)
	_, err = w.store.Reply(ctx, b.GRN, m.ID, "hello")
	require.NoError(t, err)
	got, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Len(t, got, 1, "a member reads the replies of an active bot")

	// Replies of one instant page by their id, none twice and none
	// left out (#2957).
	for _, body := range []string{"a", "b", "c"} {
		m, err := w.store.Send(ctx, b.GRN, w.sender, body)
		require.NoError(t, err)
		_, err = w.store.Reply(ctx, b.GRN, m.ID, body)
		require.NoError(t, err)
	}
	_, err = w.pool.Exec(ctx, `UPDATE registered_bot_mail SET created_at = $2 WHERE person_grn = $1 AND direction = 'out'`,
		w.sender.String(), got[0].CreatedAt)
	require.NoError(t, err)
	all, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, all, 4)
	walked := pagesOf(t, 1, func(f listfilter.Filter) ([]registration.Mail, error) { return w.store.Replies(ctx, w.sender, f) },
		func(m registration.Mail) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.ID) })
	assert.Equal(t, all, walked)
	got, err = w.store.Replies(ctx, w.owner, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, got, "the owner reads no one else's mail")

	_, err = w.pool.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.sender.String())
	require.NoError(t, err)
	got, err = w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, got, "one who is suspended reads none")
	_, err = w.pool.Exec(ctx, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, w.sender.String())
	require.NoError(t, err)

	require.NoError(t, w.store.End(ctx, b.GRN))
	_, err = w.store.SetIsolation(ctx, b.GRN, registration.IsolationIsolated)
	assert.ErrorIs(t, err, registration.ErrWrongState)
	got, err = w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, got, "after the end nobody reads the replies")
}

// activeRegistration registers owner's bot and has it accepted.
func activeRegistration(t *testing.T, w registrationWorld, owner grn.GRN) registration.Bot {
	t.Helper()
	ctx := context.Background()
	b, err := w.store.Request(ctx, w.org, owner, offer)
	require.NoError(t, err)
	b, err = w.store.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(t, err)
	return b
}

// issue gives the bot a credential and answers its token.
func issue(t *testing.T, w registrationWorld, b registration.Bot) registration.Credential {
	t.Helper()
	c, err := registration.NewCredential()
	require.NoError(t, err)
	require.NoError(t, w.store.IssueCredential(context.Background(), b.GRN, c.Hash))
	return c
}

// TestRegistrationStore_TheCredentialStandsForTheActiveRegistrationAlone
// holds #2775 against the schema: only an active bot is given one (who
// is given it is the policy's, ADR-0351), a second replaces the first, and the credential stops
// standing for the bot when the registration ends and when its
// registrant is removed or leaves, which is the same cascade as the mail.
func TestRegistrationStore_TheCredentialStandsForTheActiveRegistrationAlone(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "regcred")
	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	c, err := registration.NewCredential()
	require.NoError(t, err)
	assert.ErrorIs(t, w.store.IssueCredential(ctx, requested.GRN, c.Hash), registration.ErrNotActive)
	assert.ErrorIs(t, w.store.IssueCredential(ctx, registration.NewBotGRN(w.org, "reg-missing"), c.Hash), registration.ErrBotNotFound)

	b, err := w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	_, err = w.store.Authenticate(ctx, c.Hash)
	assert.ErrorIs(t, err, registration.ErrCredentialInvalid, "a refused issue leaves nothing")

	first := issue(t, w, b)
	got, err := w.store.Authenticate(ctx, first.Hash)
	require.NoError(t, err)
	assert.Equal(t, b.GRN, got)
	none, err := w.store.Accesses(ctx, b.GRN, listfilter.Filter{})
	require.NoError(t, err)
	assert.Empty(t, none, "the first collection writes no entry")
	second := issue(t, w, b)
	_, err = w.store.Authenticate(ctx, first.Hash)
	assert.ErrorIs(t, err, registration.ErrCredentialInvalid, "a rotation revokes the old at once")
	rotations, err := w.store.Accesses(ctx, b.GRN, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, rotations, 1, "and is written to the access record")
	assert.Equal(t, registration.TargetCredential, rotations[0].Target)
	assert.Equal(t, registration.ActorOwner, rotations[0].Actor)
	_, err = w.store.Authenticate(ctx, second.Hash)
	require.NoError(t, err)
	_, err = w.store.Authenticate(ctx, registration.HashCredential("garam_rbt_unknown"))
	assert.ErrorIs(t, err, registration.ErrCredentialInvalid)

	// The credential's mail is the bot's: it takes and answers it and
	// no other bot's.
	mail, err := w.store.Send(ctx, b.GRN, w.sender, "hello")
	require.NoError(t, err)
	other := activeRegistration(t, w, w.owner)
	_, err = w.store.Reply(ctx, other.GRN, mail.ID, "not mine")
	assert.ErrorIs(t, err, registration.ErrMailNotFound)
	require.NoError(t, w.store.Take(ctx, b.GRN, mail.ID))
	_, err = w.store.Reply(ctx, b.GRN, mail.ID, "hi")
	require.NoError(t, err)

	t.Run("ending revokes it", func(t *testing.T) {
		require.NoError(t, w.store.End(ctx, b.GRN))
		_, err := w.store.Authenticate(ctx, second.Hash)
		assert.ErrorIs(t, err, registration.ErrCredentialInvalid)
		assert.ErrorIs(t, w.store.IssueCredential(ctx, b.GRN, second.Hash), registration.ErrNotActive)
		assert.Equal(t, 0, countRows(t, w.pool, `SELECT count(*) FROM registered_bot_credentials WHERE bot_grn = $1`, b.GRN.String()),
			"the hash is deleted, not only refused")
	})
}

// TestRegistrationStore_RemovalAndLeavingRevokeTheCredential holds the
// two ways a registrant stops being a member, each by its own call.
func TestRegistrationStore_RemovalAndLeavingRevokeTheCredential(t *testing.T) {
	ctx := context.Background()
	for name, authorizedAs := range map[string]org.Role{"removed by an administrator": org.RoleMember, "leaving": ""} {
		t.Run(name, func(t *testing.T) {
			w := newRegistrationWorld(t, "regleave")
			b := activeRegistration(t, w, w.owner)
			c := issue(t, w, b)
			_, err := w.store.RecordAccess(ctx, b.GRN, registration.ActorOwner, registration.TargetMailbox, time.Now().Add(-time.Second))
			require.NoError(t, err)
			_, err = w.store.Authenticate(ctx, c.Hash)
			require.NoError(t, err)

			require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, authorizedAs))
			_, err = w.store.Authenticate(ctx, c.Hash)
			assert.ErrorIs(t, err, registration.ErrCredentialInvalid)
			entries, err := w.store.Accesses(ctx, b.GRN, listfilter.Filter{})
			require.NoError(t, err)
			assert.Len(t, entries, 1, "who opened the bot stays with the organization")
			kept, err := w.store.Get(ctx, b.GRN)
			require.NoError(t, err)
			assert.Equal(t, registration.StateEnded, kept.State, "leaving ends the registration (ADR-0393 decision 7)")
		})
	}
}

// TestRegistrationStore_TheAccessRecordKeepsWhoOpenedTheBot holds the
// record against the schema: an active bot takes an entry, newest first
// and paged by time, an ended one takes none and keeps what it has.
func TestRegistrationStore_TheAccessRecordKeepsWhoOpenedTheBot(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "regtrace")
	b := activeRegistration(t, w, w.owner)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	for i, step := range []struct {
		actor  registration.Actor
		target registration.Target
	}{
		{registration.ActorOwner, registration.TargetMailbox},
		{registration.ActorPersonalBot, registration.TargetChat},
		{registration.ActorOwner, registration.TargetChat},
	} {
		a, err := w.store.RecordAccess(ctx, b.GRN, step.actor, step.target, base.Add(time.Duration(i/2)*time.Minute))
		require.NoError(t, err)
		assert.False(t, a.RecordedAt.IsZero())
	}
	entries, err := w.store.Accesses(ctx, b.GRN, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, entries, 3)
	assert.Equal(t, registration.ActorOwner, entries[0].Actor)
	assert.Equal(t, registration.TargetChat, entries[0].Target)
	// The two older entries share an instant: pages of one reach each
	// once (#2957).
	walked := pagesOf(t, 1, func(f listfilter.Filter) ([]registration.Access, error) { return w.store.Accesses(ctx, b.GRN, f) },
		func(a registration.Access) listfilter.Cursor { return listfilter.At(a.OpenedAt, a.ID) })
	assert.Equal(t, entries, walked, "asking again after the last of a page reaches the rest")

	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.RecordAccess(ctx, requested.GRN, registration.ActorOwner, registration.TargetChat, base)
	assert.ErrorIs(t, err, registration.ErrNotActive)
	_, err = w.store.RecordAccess(ctx, registration.NewBotGRN(w.org, "reg-missing"), registration.ActorOwner, registration.TargetChat, base)
	assert.ErrorIs(t, err, registration.ErrBotNotFound)

	require.NoError(t, w.store.End(ctx, b.GRN))
	_, err = w.store.RecordAccess(ctx, b.GRN, registration.ActorOwner, registration.TargetChat, base)
	assert.ErrorIs(t, err, registration.ErrNotActive)
	kept, err := w.store.Accesses(ctx, b.GRN, listfilter.Filter{})
	require.NoError(t, err)
	assert.Len(t, kept, 3, "the record stays with the organization")
}

// TestRegistrationStore_AFloodNeitherErasesNorHidesEntries holds the
// limits of the access record against the schema: a credential writes
// at most a minute's worth of entries, a record that holds as many as
// it may refuses more and marks the registration, and a rotation is
// still written beside a full record.
func TestRegistrationStore_AFloodNeitherErasesNorHidesEntries(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "regflood")
	b := activeRegistration(t, w, w.owner)
	issue(t, w, b)
	opened := time.Now().Add(-time.Minute)

	for i := 0; i < registration.MaxTraceWritesPerMinute; i++ {
		_, err := w.store.RecordAccess(ctx, b.GRN, registration.ActorOwner, registration.TargetChat, opened)
		require.NoError(t, err)
	}
	_, err := w.store.RecordAccess(ctx, b.GRN, registration.ActorOwner, registration.TargetChat, opened)
	assert.ErrorIs(t, err, registration.ErrTraceRate, "past a minute's writes")
	held, err := w.store.Get(ctx, b.GRN)
	require.NoError(t, err)
	assert.True(t, held.TraceFullAt.IsZero(), "a rate refusal does not say the record is full")

	// Fill the record as old entries, so the rate window is clear.
	_, err = w.pool.Exec(ctx, `INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at, recorded_at)
		SELECT $1, 'owner', 'chat', now(), now() - interval '1 hour' FROM generate_series(1, $2::int)`,
		b.GRN.String(), registration.MaxTraces-registration.MaxTraceWritesPerMinute)
	require.NoError(t, err)
	// Wait out the minute without sleeping: age the entries written above.
	_, err = w.pool.Exec(ctx, `UPDATE registered_bot_access_traces SET recorded_at = now() - interval '1 hour'`)
	require.NoError(t, err)
	_, err = w.store.RecordAccess(ctx, b.GRN, registration.ActorOwner, registration.TargetChat, opened)
	assert.ErrorIs(t, err, registration.ErrTraceFull)
	held, err = w.store.Get(ctx, b.GRN)
	require.NoError(t, err)
	assert.False(t, held.TraceFullAt.IsZero(), "the organization sees the record is full")
	assert.Equal(t, registration.MaxTraces, countRows(t, w.pool,
		`SELECT count(*) FROM registered_bot_access_traces WHERE bot_grn = $1`, b.GRN.String()), "nothing was dropped")

	issue(t, w, b)
	assert.Equal(t, 1, countRows(t, w.pool,
		`SELECT count(*) FROM registered_bot_access_traces WHERE bot_grn = $1 AND target = 'credential'`, b.GRN.String()),
		"a rotation is written beside a full record")
}

// seatOf is the address of the seat a member's bot is in.
func (w registrationWorld) seatOf(bot grn.GRN) grn.GRN {
	var address string
	if err := w.pool.QueryRow(context.Background(), `SELECT seat_grn FROM registered_bots WHERE grn = $1`, bot.String()).Scan(&address); err != nil {
		panic(err)
	}
	g, err := grn.Parse(address)
	if err != nil {
		panic(err)
	}
	return g
}
