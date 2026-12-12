package integration_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/org"
	orgpg "github.com/garamsh/garam/platform/internal/org/postgres"
	"github.com/garamsh/garam/platform/internal/registration"
	registrationpg "github.com/garamsh/garam/platform/internal/registration/postgres"
	"github.com/garamsh/garam/platform/internal/user"
	userpg "github.com/garamsh/garam/platform/internal/user/postgres"
)

// registrationWorld is an organization with the owner of a bot, a
// member who writes to it and one who does not.
type registrationWorld struct {
	users         *userpg.Store
	orgs          *orgpg.Store
	store         registration.Store
	org           grn.GRN
	owner, sender grn.GRN
}

func newRegistrationWorld(t *testing.T, name string) registrationWorld {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	users, orgs := userpg.New(p), orgpg.New(p)
	w := registrationWorld{
		users: users, orgs: orgs, store: registrationpg.New(p), org: grnOf("org", name),
		owner: grnOf("user", name+"-owner"), sender: grnOf("user", name+"-sender"),
	}
	require.NoError(t, users.Create(ctx, user.New(w.owner, "Ada")))
	require.NoError(t, users.Create(ctx, user.New(w.sender, "Bob")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(w.org, name)))
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(w.org, w.owner, org.RoleMember)))
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(w.org, w.sender, org.RoleMember)))
	return w
}

var offer = registration.Offer{
	Name: "Reviewer", Soul: "Reads pull requests.",
	RunsOn: registration.RunsOnMemberPC, Isolation: registration.IsolationOnThisPC,
}

// TestRegistrationStore_TheHandshakeHoldsAgainstTheSchema holds #2501
// against the schema: an offer waits until it is accepted for the SOUL
// that was read, an invitation waits for its owner, mail reaches only
// an active registration, ending keeps the record and its mail, and
// a person who leaves the organization takes the registrations with
// them.
func TestRegistrationStore_TheHandshakeHoldsAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "reghand")

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	assert.Equal(t, registration.StateRequested, b.State)
	assert.Equal(t, registration.StartedByOwner, b.StartedBy)
	assert.Equal(t, 1, b.SoulVersion)
	assert.Equal(t, "Ada", b.OwnerName)
	assert.Equal(t, "Reads pull requests.", b.Soul)

	_, err = w.store.Send(ctx, b.GRN, w.sender, "too early")
	assert.ErrorIs(t, err, registration.ErrNotActive)
	_, err = w.store.ReviseSoul(ctx, b.GRN, w.sender, "not mine")
	assert.ErrorIs(t, err, registration.ErrBotNotFound, "another member's registration is not found")
	revised, err := w.store.ReviseSoul(ctx, b.GRN, w.owner, "Reads and answers.")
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
	_, err = w.store.ReviseSoul(ctx, b.GRN, w.owner, "late")
	assert.ErrorIs(t, err, registration.ErrWrongState)

	iso, err := w.store.SetIsolation(ctx, b.GRN, w.owner, registration.IsolationIsolated)
	require.NoError(t, err)
	assert.Equal(t, registration.IsolationIsolated, iso.Isolation)

	m, err := w.store.Send(ctx, b.GRN, w.sender, "hello")
	require.NoError(t, err)
	waiting, err := w.store.Waiting(ctx, b.GRN, registration.MaxMail)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	reply, err := w.store.Reply(ctx, b.GRN, m.ID, "hi back")
	require.NoError(t, err)
	assert.Equal(t, m.ID, reply.InReplyTo)
	replies, err := w.store.Replies(ctx, w.sender, time.Now().Add(time.Minute), registration.MaxMail)
	require.NoError(t, err)
	require.Len(t, replies, 1)
	require.NoError(t, w.store.Take(ctx, b.GRN, m.ID))
	require.NoError(t, w.store.Take(ctx, b.GRN, m.ID), "taking twice changes nothing")

	listed, err := w.store.ListActive(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, registration.RunsOnMemberPC, listed[0].RunsOn)

	require.NoError(t, w.store.End(ctx, b.GRN))
	require.NoError(t, w.store.End(ctx, b.GRN), "ending twice changes nothing")
	kept, err := w.store.Get(ctx, b.GRN)
	require.NoError(t, err, "the record stays")
	assert.Equal(t, registration.StateEnded, kept.State)
	assert.False(t, kept.EndedAt.IsZero())
	listed, err = w.store.ListActive(ctx, w.org)
	require.NoError(t, err)
	assert.Empty(t, listed)
	_, err = w.store.Send(ctx, b.GRN, w.sender, "after the end")
	assert.ErrorIs(t, err, registration.ErrNotActive)
	replies, err = w.store.Replies(ctx, w.sender, time.Now().Add(time.Minute), registration.MaxMail)
	require.NoError(t, err)
	assert.Empty(t, replies, "after the end nobody reads the mail, which stays with the organization")
	_, err = w.store.Send(ctx, registration.NewBotGRN(w.org, "reg-missing"), w.sender, "x")
	assert.ErrorIs(t, err, registration.ErrBotNotFound)

	all, err := w.store.ListAll(ctx, w.org, nil)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, org.RoleMember))
	all, err = w.store.ListAll(ctx, w.org, nil)
	require.NoError(t, err)
	assert.Empty(t, all, "leaving the organization takes the registrations")
}

// TestRegistrationStore_AnInvitationWaitsForItsOwner holds the other
// direction of the handshake: the owner answers by attaching the SOUL,
// and the registration is active only when an administrator accepts
// it with the SOUL in view.
func TestRegistrationStore_AnInvitationWaitsForItsOwner(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "reginv")
	outsider := grnOf("user", "reginv-outsider")
	require.NoError(t, w.users.Create(ctx, user.New(outsider, "Eve")))
	_, err := w.store.Invite(ctx, w.org, outsider, "Triage")
	assert.ErrorIs(t, err, registration.ErrMemberNotFound, "only a member is invited")

	b, err := w.store.Invite(ctx, w.org, w.owner, "Triage")
	require.NoError(t, err)
	assert.Equal(t, registration.StateInvited, b.State)
	assert.Equal(t, registration.StartedByOrganization, b.StartedBy)
	assert.Zero(t, b.SoulVersion, "an invitation holds no SOUL")
	_, err = w.store.Approve(ctx, b.GRN, 1)
	assert.ErrorIs(t, err, registration.ErrWrongState, "the organization cannot accept before a SOUL is attached")
	_, err = w.store.Answer(ctx, b.GRN, w.sender, offer)
	assert.ErrorIs(t, err, registration.ErrBotNotFound, "another member cannot answer it")
	got, err := w.store.Answer(ctx, b.GRN, w.owner, offer)
	require.NoError(t, err)
	assert.Equal(t, registration.StateRequested, got.State)
	assert.True(t, got.DecidedAt.IsZero(), "nothing is decided yet")
	assert.Equal(t, "Reads pull requests.", got.Soul)
	assert.Equal(t, 1, got.SoulVersion)
	_, err = w.store.Answer(ctx, b.GRN, w.owner, offer)
	assert.ErrorIs(t, err, registration.ErrWrongState, "answered once")
	_, err = w.store.Send(ctx, b.GRN, w.sender, "too early")
	assert.ErrorIs(t, err, registration.ErrNotActive)
	active, err := w.store.Approve(ctx, b.GRN, 1)
	require.NoError(t, err)
	assert.Equal(t, registration.StateActive, active.State)
	assert.False(t, active.DecidedAt.IsZero())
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
	_, err = w.store.Invite(ctx, w.org, w.owner, "Triage")
	assert.ErrorIs(t, err, registration.ErrTooManyRegistrations, "an invitation counts too")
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
	newest, err := w.store.Replies(ctx, w.owner, time.Now().Add(time.Minute), 1)
	require.NoError(t, err)
	require.Len(t, newest, 1)
	older, err := w.store.Replies(ctx, w.owner, newest[0].CreatedAt, registration.MaxMail)
	require.NoError(t, err)
	assert.Empty(t, older, "a page before the oldest reply holds none")
}

// TestRegistrationStore_ChangeOfPlaceAndWhoReadsReplies holds against
// the schema that a change of place reaches the administrators as a
// change: while requested it raises the version they must name, and
// once active it is stamped; and that replies are read only by a
// current member while the registration is active.
func TestRegistrationStore_ChangeOfPlaceAndWhoReadsReplies(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "regplace")

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	b, err = w.store.SetRunsOn(ctx, b.GRN, w.owner, registration.RunsOnCluster)
	require.NoError(t, err)
	assert.Equal(t, 2, b.SoulVersion, "a change while requested is a new thing to read")
	assert.True(t, b.PlaceChangedAt.IsZero())
	b, err = w.store.SetRunsOn(ctx, b.GRN, w.owner, registration.RunsOnCluster)
	require.NoError(t, err)
	assert.Equal(t, 2, b.SoulVersion, "the same place is no change")
	_, err = w.store.Approve(ctx, b.GRN, 1)
	assert.ErrorIs(t, err, registration.ErrSoulChanged)
	b, err = w.store.Approve(ctx, b.GRN, 2)
	require.NoError(t, err)

	b, err = w.store.SetIsolation(ctx, b.GRN, w.owner, registration.IsolationOnThisPC)
	require.NoError(t, err)
	assert.True(t, b.PlaceChangedAt.IsZero(), "the same isolation is no change")
	b, err = w.store.SetIsolation(ctx, b.GRN, w.owner, registration.IsolationIsolated)
	require.NoError(t, err)
	assert.False(t, b.PlaceChangedAt.IsZero(), "an active bot's change is recorded")
	assert.Equal(t, registration.StateActive, b.State, "and nothing asks again")
	assert.Equal(t, 2, b.SoulVersion)
	_, err = w.store.SetRunsOn(ctx, b.GRN, w.sender, registration.RunsOnMemberPC)
	assert.Error(t, err, "only its owner moves it")

	m, err := w.store.Send(ctx, b.GRN, w.sender, "hi")
	require.NoError(t, err)
	_, err = w.store.Reply(ctx, b.GRN, m.ID, "hello")
	require.NoError(t, err)
	got, err := w.store.Replies(ctx, w.sender, time.Now().Add(time.Minute), registration.MaxMail)
	require.NoError(t, err)
	assert.Len(t, got, 1, "a member reads the replies of an active bot")
	got, err = w.store.Replies(ctx, w.owner, time.Now().Add(time.Minute), registration.MaxMail)
	require.NoError(t, err)
	assert.Empty(t, got, "the owner reads no one else's mail")

	require.NoError(t, w.store.End(ctx, b.GRN))
	_, err = w.store.SetRunsOn(ctx, b.GRN, w.owner, registration.RunsOnMemberPC)
	assert.ErrorIs(t, err, registration.ErrWrongState)
	got, err = w.store.Replies(ctx, w.sender, time.Now().Add(time.Minute), registration.MaxMail)
	require.NoError(t, err)
	assert.Empty(t, got, "after the end nobody reads the replies")
}
