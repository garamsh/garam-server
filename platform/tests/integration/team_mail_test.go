package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// teamMailWorld is an organization with a team, one above it and one
// that stands apart, an administrator, and members who are in every
// team: Ada, whose bot is Reviewer, Bob and Cy.
type teamMailWorld struct {
	mailWorld
	t               *testing.T
	mail            *teammail.Service
	team, top, side grn.GRN
	admin, cy       grn.GRN
	// refused are the pairs of a writer and a bot that may not be sent
	// what they wrote, by their GRNs.
	refused map[[2]string]bool
}

func newTeamMailWorld(t *testing.T, name string) *teamMailWorld {
	t.Helper()
	ctx := context.Background()
	w := &teamMailWorld{mailWorld: newMailWorld(t, name), t: t, refused: map[[2]string]bool{}}
	w.mail = teammail.NewService(teammailpg.New(w.pool))
	w.admin, w.cy = grnOf("user", name+"-admin"), grnOf("user", name+"-cy")
	for who, role := range map[grn.GRN]org.Role{w.admin: org.RoleAdmin, w.cy: org.RoleMember} {
		require.NoError(t, w.users.Create(ctx, user.New(who, "Of "+who.Identifier)))
		require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, who, role)))
	}
	w.top, w.team, w.side = w.group(name+"-top"), w.group(name+"-team"), w.group(name+"-side")
	require.NoError(t, w.patch(w.team, org.GroupPatch{Parent: &w.top}))
	return w
}

func (w *teamMailWorld) group(id string) grn.GRN {
	w.t.Helper()
	g := grn.New(w.org.Identifier, "group", id)
	require.NoError(w.t, w.orgs.CreateGroup(context.Background(), org.NewGroup(g, id, w.org)))
	for _, who := range []grn.GRN{w.owner, w.sender, w.cy, w.registered, w.declared} {
		w.exec(w.t, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, g.String(), who.String())
	}
	return g
}

func (w *teamMailWorld) patch(g grn.GRN, p org.GroupPatch) error {
	_, err := w.orgs.UpdateGroup(context.Background(), g, p)
	return err
}

// names has the team name who is at address as its contact, nobody
// where it is empty.
func (w *teamMailWorld) names(g grn.GRN, address string) {
	w.t.Helper()
	require.NoError(w.t, w.patch(g, org.GroupPatch{Contact: &address}))
}

func (w *teamMailWorld) seat() string { return contact.SeatOf(w.registered).String() }

func (w *teamMailWorld) ask(_ context.Context, pairs []teammail.Pair) ([]bool, error) {
	out := make([]bool, len(pairs))
	for i, p := range pairs {
		out[i] = !w.refused[[2]string{p.Writer.GRN, p.Bot.GRN}]
	}
	return out, nil
}

func (w *teamMailWorld) party(who grn.GRN) teammail.Party {
	switch who {
	case w.registered:
		return teammail.Party{GRN: who.String(), Owner: w.owner.String()}
	case w.declared, w.second:
		return teammail.Party{GRN: who.String(), Owner: w.org.String()}
	}
	return teammail.Party{GRN: who.String(), Owner: who.String()}
}

func (w *teamMailWorld) send(from, to grn.GRN, body string) (teammail.Piece, []teammail.Named, error) {
	return w.mail.Deliver(context.Background(), w.org, teammail.Draft{Team: to.String(), Writer: w.party(from), Body: body}, w.ask)
}

func (w *teamMailWorld) sent(from, to grn.GRN, body string) string {
	w.t.Helper()
	p, _, err := w.send(from, to, body)
	require.NoError(w.t, err)
	return p.ID
}

// reads answers the bodies of what who receives.
func (w *teamMailWorld) reads(who grn.GRN) []string {
	w.t.Helper()
	got, err := w.mail.Received(context.Background(), w.org, contact.AddressOf(who.String()), teammail.MaxPage, listfilter.Cursor{}, w.ask)
	require.NoError(w.t, err)
	assert.False(w.t, got.More)
	out := []string{}
	for _, p := range got.Pieces {
		out = append(out, p.Body)
	}
	return out
}

func (w *teamMailWorld) take(who grn.GRN, id string) error {
	_, err := w.mail.Hold(context.Background(), w.org, id, w.party(who), w.ask)
	return err
}

func (w *teamMailWorld) answer(who grn.GRN, id, body string) error {
	_, err := w.mail.Respond(context.Background(), w.org, id, w.party(who), body, w.ask, func(teammail.Party) error { return nil })
	return err
}

func (w *teamMailWorld) suspend(who grn.GRN) {
	w.exec(w.t, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, who.String())
}

func (w *teamMailWorld) leaves(who, g grn.GRN) {
	w.exec(w.t, `DELETE FROM group_members WHERE group_grn = $1 AND member_grn = $2`, g.String(), who.String())
}

func way(teams ...grn.GRN) []string {
	out := []string{}
	for _, t := range teams {
		out = append(out, t.String())
	}
	return out
}

func wayOf(named []teammail.Named) []string {
	out := []string{}
	for _, n := range named {
		out = append(out, n.ID)
	}
	return out
}

// TestTeamMail_IsReceivedByTheNearestContactWhoCan walks a contact of
// each kind through what stops them, and holds that the next above
// receives, and past the top the administrators, with the answer to the
// send saying so.
func TestTeamMail_IsReceivedByTheNearestContactWhoCan(t *testing.T) {
	w := newTeamMailWorld(t, "tmwho")
	_, to, err := w.send(w.cy, w.team, "nobody")
	require.NoError(t, err)
	assert.Empty(t, to)
	assert.Equal(t, []string{"nobody"}, w.reads(w.admin))
	assert.Empty(t, w.reads(w.owner))

	w.names(w.top, w.sender.String())
	_, to, err = w.send(w.cy, w.team, "above")
	require.NoError(t, err)
	assert.Equal(t, way(w.team, w.top), wayOf(to))
	assert.Equal(t, []string{"above"}, w.reads(w.sender), "and not what came before for others")
	assert.Equal(t, []string{"nobody"}, w.reads(w.admin))

	w.names(w.team, w.seat())
	_, to, err = w.send(w.cy, w.team, "own")
	require.NoError(t, err)
	assert.Equal(t, way(w.team), wayOf(to))
	assert.Equal(t, []string{"nobody", "above", "own"}, w.reads(w.registered), "whom the team names reads all that waits")
	assert.Empty(t, w.reads(w.sender))
	assert.Empty(t, w.reads(w.admin))
	assert.Empty(t, w.reads(w.owner), "the bot receives, not whose it is")

	w.leaves(w.owner, w.team)
	assert.Empty(t, w.reads(w.registered), "its owner is out of the team")
	assert.Equal(t, []string{"above", "own"}, w.reads(w.sender))
	assert.Equal(t, []string{"nobody"}, w.reads(w.admin))

	w.suspend(w.sender)
	assert.Equal(t, []string{"nobody", "above", "own"}, w.reads(w.admin))
}

// TestTeamMail_AWriterIsPassedOver holds that nobody receives what they
// wrote, and that one whom nobody else would read is refused.
func TestTeamMail_AWriterIsPassedOver(t *testing.T) {
	w := newTeamMailWorld(t, "tmself")
	w.names(w.team, w.cy.String())
	id := w.sent(w.cy, w.team, "to the others")
	assert.Empty(t, w.reads(w.cy))
	assert.Equal(t, []string{"to the others"}, w.reads(w.admin))
	assert.ErrorIs(t, w.take(w.cy, id), teammail.ErrNotFound)

	w.names(w.team, "")
	_, _, err := w.send(w.admin, w.team, "hello?")
	assert.ErrorIs(t, err, teammail.ErrSelf)
	_, _, err = w.send(w.cy, grn.New(w.org.Identifier, "group", "nowhere"), "hello?")
	assert.ErrorIs(t, err, teammail.ErrTeamNotFound)
	_, _, err = w.send(w.cy, grn.New("other", "group", "nowhere"), "hello?")
	assert.ErrorIs(t, err, teammail.ErrTeamNotFound)
}

// TestTeamMail_WhoMayNotBeWrittenToReceivesNothing has a contact the
// writer may not write to: the next above receives, the answer is that
// of a team that names nobody, and a contact named later is no other.
func TestTeamMail_WhoMayNotBeWrittenToReceivesNothing(t *testing.T) {
	w := newTeamMailWorld(t, "tmhidden")
	w.names(w.top, w.sender.String())
	_, plain, err := w.send(w.second, w.team, "before")
	require.NoError(t, err)

	w.refused[[2]string{w.second.String(), w.declared.String()}] = true
	w.names(w.team, w.declared.String())
	assert.Equal(t, []string{"before"}, w.reads(w.sender), "named after it came")
	assert.Empty(t, w.reads(w.declared))
	_, to, err := w.send(w.second, w.team, "hidden")
	require.NoError(t, err)
	assert.Equal(t, plain, to)
	open := w.sent(w.cy, w.team, "open")
	assert.Equal(t, []string{"open"}, w.reads(w.declared))
	assert.Equal(t, []string{"before", "hidden"}, w.reads(w.sender))

	// A verdict that turns takes the piece out of the hands that held it.
	require.NoError(t, w.take(w.declared, open))
	w.refused[[2]string{w.cy.String(), w.declared.String()}] = true
	assert.ErrorIs(t, w.answer(w.declared, open, "late"), teammail.ErrNotFound)
	require.NoError(t, w.take(w.sender, open))
}

// TestTeamMail_AMoveShowsNothingThatWaits holds garam ADR-0411: a team
// moved under one whose contact somebody is gives them what comes and
// not what came, and another contact above none either.
func TestTeamMail_AMoveShowsNothingThatWaits(t *testing.T) {
	w := newTeamMailWorld(t, "tmmove")
	w.names(w.top, w.sender.String())
	w.names(w.side, w.cy.String())
	w.sent(w.second, w.team, "came")
	w.names(w.team, w.owner.String())
	w.sent(w.second, w.team, "came to its own")

	require.NoError(t, w.patch(w.team, org.GroupPatch{Parent: &w.side}))
	assert.Empty(t, w.reads(w.cy))
	assert.Equal(t, []string{"came", "came to its own"}, w.reads(w.owner))
	w.names(w.team, "")
	assert.Equal(t, []string{"came to its own"}, w.reads(w.cy), "which the right to add members was asked for")
	assert.Equal(t, []string{"came"}, w.reads(w.sender), "who received it goes on receiving it")

	w.sent(w.second, w.team, "comes")
	assert.Equal(t, []string{"came to its own", "comes"}, w.reads(w.cy))
	w.names(w.top, w.owner.String())
	assert.Equal(t, []string{"came"}, w.reads(w.sender), "also once another is named in their place")
	assert.Empty(t, w.reads(w.owner))
	w.leaves(w.sender, w.top)
	assert.Empty(t, w.reads(w.sender))
	assert.Equal(t, []string{"came"}, w.reads(w.admin))
}

// TestTeamMail_OfTwoWhoTakeAtOnceOneHolds has the two administrators
// take one piece together, fifty times.
func TestTeamMail_OfTwoWhoTakeAtOnceOneHolds(t *testing.T) {
	w := newTeamMailWorld(t, "tmtake")
	w.exec(t, `UPDATE org_members SET role = 'admin' WHERE user_grn = $1`, w.sender.String())
	for i := range 50 {
		id := w.sent(w.cy, w.team, fmt.Sprint("piece ", i))
		act := w.take
		if i%2 == 1 {
			act = func(who grn.GRN, id string) error { return w.answer(who, id, "done") }
		}
		a, b := together(func() error { return act(w.admin, id) }, func() error { return act(w.sender, id) })
		won, lost, by := a, b, w.admin
		if a != nil {
			won, lost, by = b, a, w.sender
		}
		require.NoError(t, won)
		if i%2 == 1 {
			require.ErrorIs(t, lost, teammail.ErrAnswered)
			continue
		}
		require.ErrorIs(t, lost, teammail.ErrHeld)
		require.NoError(t, w.take(by, id), "one who holds it takes it again")
		require.NoError(t, w.answer(by, id, "done"))
	}
	assert.Equal(t, 50, w.count(t, `SELECT count(*) FROM team_mail WHERE direction = 'out' AND org_grn = $1`, w.org.String()))
}

// TestTeamMail_AChangeOfContactAndATakeGoInTurn changes the contact
// while the old one answers, fifty times: either they answered before
// it, or nothing was answered and the new one may.
func TestTeamMail_AChangeOfContactAndATakeGoInTurn(t *testing.T) {
	w := newTeamMailWorld(t, "tmturn")
	for i := range 50 {
		w.names(w.team, w.owner.String())
		id := w.sent(w.cy, w.team, fmt.Sprint("piece ", i))
		next := w.sender.String()
		answered, changed := together(
			func() error { return w.answer(w.owner, id, "mine") },
			func() error { return w.patch(w.team, org.GroupPatch{Contact: &next}) },
		)
		require.NoError(t, changed)
		if answered == nil {
			require.ErrorIs(t, w.answer(w.sender, id, "mine"), teammail.ErrAnswered)
			continue
		}
		require.ErrorIs(t, answered, teammail.ErrNotFound)
		require.NoError(t, w.answer(w.sender, id, "mine"))
	}
}

// TestTeamMail_AnAnswerWaitsForAChangeThatHasBegun has a change of the
// contact hold the organization's lock and not be done: the old one's
// answer waits for it, and is then nobody's who receives.
func TestTeamMail_AnAnswerWaitsForAChangeThatHasBegun(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "tmbegun")
	w.names(w.team, w.owner.String())
	id := w.sent(w.cy, w.team, "piece")
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.org.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE groups SET contact_grn = $2 WHERE grn = $1`, w.team.String(), w.sender.String())
	require.NoError(t, err)
	answered := make(chan error, 1)
	go func() { answered <- w.answer(w.owner, id, "mine") }()
	select {
	case err := <-answered:
		require.Failf(t, "answered before the change was done", "%v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, tx.Commit(ctx))
	assert.ErrorIs(t, <-answered, teammail.ErrNotFound)
	require.NoError(t, w.answer(w.sender, id, "mine"))
}

// TestTeamMail_AHolderWhoReceivesNoLongerIsNone holds that a piece is
// free again once its holder cannot answer it.
func TestTeamMail_AHolderWhoReceivesNoLongerIsNone(t *testing.T) {
	w := newTeamMailWorld(t, "tmfree")
	w.names(w.team, w.seat())
	w.names(w.top, w.sender.String())
	id := w.sent(w.cy, w.team, "take me")
	require.NoError(t, w.take(w.registered, id))
	assert.ErrorIs(t, w.take(w.sender, id), teammail.ErrNotFound)

	w.leaves(w.owner, w.team)
	assert.ErrorIs(t, w.answer(w.registered, id, "late"), teammail.ErrNotFound)
	got, err := w.mail.Received(context.Background(), w.org, w.sender.String(), 10, listfilter.Cursor{}, w.ask)
	require.NoError(t, err)
	require.Len(t, got.Pieces, 1)
	assert.Empty(t, got.Pieces[0].Holder)
	assert.True(t, got.Pieces[0].HeldAt.IsZero())
	require.NoError(t, w.answer(w.sender, id, "I have it"))
}

// TestTeamMail_TheAnswerIsForWhoWroteAlone follows an answer to a
// person and to a bot, and what a new contact sees of it.
func TestTeamMail_TheAnswerIsForWhoWroteAlone(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "tmreply")
	w.names(w.team, w.seat())
	for _, from := range []grn.GRN{w.cy, w.second} {
		require.NoError(t, w.answer(w.registered, w.sent(from, w.team, "question"), "answer"))
	}
	assert.Empty(t, w.reads(w.registered))
	w.names(w.team, w.sender.String())
	assert.Empty(t, w.reads(w.sender), "what is answered is no new contact's to read")

	page := listfilter.Filter{Limit: 10}
	mine, err := w.mail.Replies(ctx, w.cy, page)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, []string{"answer", w.team.String(), w.registered.String(), "Reviewer"},
		[]string{mine[0].Body, mine[0].Team, mine[0].By.GRN, mine[0].ByName})
	for _, other := range []grn.GRN{w.sender, w.owner, w.admin} {
		others, err := w.mail.Replies(ctx, other, page)
		require.NoError(t, err)
		assert.Empty(t, others)
	}

	waiting, err := w.mail.AnswersWaiting(ctx, w.org, w.second, page)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	assert.ErrorIs(t, w.mail.TakeAnswer(ctx, w.org, w.declared, waiting[0].ID), teammail.ErrNotFound)
	for range 2 {
		require.NoError(t, w.mail.TakeAnswer(ctx, w.org, w.second, waiting[0].ID))
	}
	waiting, err = w.mail.AnswersWaiting(ctx, w.org, w.second, page)
	require.NoError(t, err)
	assert.Empty(t, waiting)

	// Writing back names the answer, and only one's own from that team.
	back := teammail.Draft{Team: w.team.String(), Writer: w.party(w.cy), Body: "thanks", InReplyTo: mine[0].ID}
	p, _, err := w.mail.Deliver(ctx, w.org, back, w.ask)
	require.NoError(t, err)
	assert.Equal(t, mine[0].ID, p.InReplyTo)
	for _, bad := range []teammail.Draft{
		{Team: w.team.String(), Writer: w.party(w.owner), Body: "x", InReplyTo: mine[0].ID},
		{Team: w.top.String(), Writer: w.party(w.cy), Body: "x", InReplyTo: mine[0].ID},
		{Team: w.team.String(), Writer: w.party(w.cy), Body: "x", InReplyTo: p.ID},
	} {
		_, _, err := w.mail.Deliver(ctx, w.org, bad, w.ask)
		assert.ErrorIs(t, err, teammail.ErrInReplyTo)
	}
	w.exec(t, `DELETE FROM org_members WHERE user_grn = $1`, w.cy.String())
	mine, err = w.mail.Replies(ctx, w.cy, page)
	require.NoError(t, err)
	assert.Empty(t, mine, "one who left reads nothing of the organization's")
}

// TestTeamMail_ARefusedAnswerTakesNothing holds that asking whether the
// writer may be answered comes before any write.
func TestTeamMail_ARefusedAnswerTakesNothing(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "tmrefuse")
	w.exec(t, `UPDATE org_members SET role = 'admin' WHERE user_grn = $1`, w.sender.String())
	id := w.sent(w.second, w.team, "question")
	refuse := func(teammail.Party) error { return teammail.ErrWriterRefused }
	_, err := w.mail.Respond(ctx, w.org, id, w.party(w.admin), "no", w.ask, refuse)
	assert.ErrorIs(t, err, teammail.ErrWriterRefused)
	_, err = w.mail.Respond(ctx, w.org, id, w.party(w.owner), "no", w.ask, refuse)
	assert.ErrorIs(t, err, teammail.ErrNotFound, "one who does not receive it learns nothing of who wrote")
	require.NoError(t, w.take(w.sender, id))

	// A writer who is gone is asked about by nobody, and the piece goes.
	require.NoError(t, w.answer(w.sender, id, "yes"))
	gone := w.sent(w.cy, w.team, "bye")
	w.exec(t, `DELETE FROM org_members WHERE user_grn = $1`, w.cy.String())
	_, err = w.mail.Respond(ctx, w.org, gone, w.party(w.admin), "ok", w.ask, refuse)
	require.NoError(t, err)
	assert.Empty(t, w.reads(w.admin))
}

// TestTeamMail_ADeletedTeamAnswersWhoWaits deletes a team with mail
// that waits and mail that was answered.
func TestTeamMail_ADeletedTeamAnswersWhoWaits(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "tmgone")
	w.names(w.top, w.sender.String())
	require.NoError(t, w.answer(w.sender, w.sent(w.cy, w.team, "answered"), "yes"))
	w.sent(w.cy, w.team, "waits")
	w.sent(w.second, w.team, "waits too")
	kept := w.sent(w.cy, w.top, "to the top")

	require.NoError(t, w.orgs.DeleteGroup(ctx, w.team))
	page := listfilter.Filter{Limit: 10}
	mine, err := w.mail.Replies(ctx, w.cy, page)
	require.NoError(t, err)
	require.Len(t, mine, 2)
	assert.True(t, mine[0].ByGaram)
	assert.Empty(t, mine[0].By.GRN)
	assert.Equal(t, w.team.Identifier, mine[0].TeamName, "under the name it had")
	assert.Contains(t, mine[0].Body, "deleted")
	assert.Equal(t, "yes", mine[1].Body)
	told, err := w.mail.AnswersWaiting(ctx, w.org, w.second, page)
	require.NoError(t, err)
	require.Len(t, told, 1)
	assert.True(t, told[0].ByGaram)

	w.suspend(w.cy)
	suspended, err := w.mail.Replies(ctx, w.cy, page)
	require.NoError(t, err)
	assert.Empty(t, suspended, "one who is suspended reads nothing of the organization's")
	w.exec(t, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, w.cy.String())

	// The one above goes too: who it had received for has nobody, so the
	// administrators do.
	under := w.group("tmgone-under")
	require.NoError(t, w.patch(under, org.GroupPatch{Parent: &w.top}))
	w.sent(w.cy, under, "beneath")
	require.NoError(t, w.answer(w.sender, kept, "yes"))
	require.NoError(t, w.orgs.DeleteGroup(ctx, w.top))
	assert.Empty(t, w.reads(w.sender))
	assert.Equal(t, []string{"beneath"}, w.reads(w.admin))
}

// TestTeamMail_WakesNobody holds ADR-0394 decision 10.
func TestTeamMail_WakesNobody(t *testing.T) {
	w := newTeamMailWorld(t, "tmquiet")
	w.names(w.team, w.declared.String())
	tables := []string{"messages", "bot_chat_turns", "registered_bot_mail"}
	before := map[string]int{}
	for _, table := range tables {
		before[table] = w.count(t, `SELECT count(*) FROM `+table)
	}
	id := w.sent(w.second, w.team, "quietly")
	require.NoError(t, w.answer(w.declared, id, "yes"))
	for _, table := range tables {
		assert.Equal(t, before[table], w.count(t, `SELECT count(*) FROM `+table), table)
	}
	assert.Equal(t, 2, w.count(t, `SELECT count(*) FROM audit_send_events WHERE sender_grn IN ($1, $2)`, w.second.String(), w.declared.String()),
		"each bot's send is on record (ADR-0106)")
}

// TestTeamMail_IsBounded fills a team to what one writer may have wait
// at it, and to what it may.
func TestTeamMail_IsBounded(t *testing.T) {
	w := newTeamMailWorld(t, "tmfull")
	fill := func(writer grn.GRN, n int) {
		w.exec(t, `INSERT INTO team_mail (org_grn, team_grn, team_name, direction, writer_grn, body, received)
			SELECT $1, $2, 'x', 'in', $3, 'x', 'admins' FROM generate_series(1, $4)`, w.org.String(), w.team.String(), writer.String(), n)
	}
	fill(w.cy, teammail.MaxOfWriter-1)
	w.sent(w.cy, w.team, "the last")
	_, _, err := w.send(w.cy, w.team, "one more")
	assert.ErrorIs(t, err, teammail.ErrSenderFull)
	w.sent(w.cy, w.top, "elsewhere")
	fill(w.sender, teammail.MaxWaiting-teammail.MaxOfWriter)
	_, _, err = w.send(w.owner, w.team, "one more")
	assert.ErrorIs(t, err, teammail.ErrTeamFull)
	assert.Equal(t, errorx.KindResourceExhausted, errorx.KindOf(err))

	// Of two sent at once for the last place, one goes.
	for range 20 {
		w.exec(t, `DELETE FROM team_mail WHERE id = (SELECT id FROM team_mail WHERE team_grn = $1 AND writer_grn = $2 LIMIT 1)`,
			w.team.String(), w.sender.String())
		a, b := together(
			func() error { _, _, err := w.send(w.owner, w.team, "a"); return err },
			func() error { _, _, err := w.send(w.second, w.team, "b"); return err },
		)
		if a != nil {
			a, b = b, a
		}
		require.NoError(t, a)
		require.ErrorIs(t, b, teammail.ErrTeamFull)
		w.exec(t, `UPDATE team_mail SET writer_grn = $2 WHERE team_grn = $1 AND body IN ('a', 'b')`, w.team.String(), w.sender.String())
	}

	// All of it is read, a page at a time, each once.
	at, seen := listfilter.Cursor{}, map[string]bool{}
	for {
		got, err := w.mail.Received(context.Background(), w.org, w.admin.String(), 100, at, w.ask)
		require.NoError(t, err)
		for _, p := range got.Pieces {
			assert.False(t, seen[p.ID])
			seen[p.ID] = true
		}
		if at = got.At; !got.More {
			break
		}
	}
	assert.Len(t, seen, teammail.MaxWaiting+1)
}

// TestTeamMail_GoesWithWhoWroteIt holds that an account and a bot take
// what they wrote and what was answered them along, and that what they
// answered stays with whom it was for.
func TestTeamMail_GoesWithWhoWroteIt(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "tmclear")
	w.names(w.top, w.cy.String())
	under := w.group("tmclear-under")
	require.NoError(t, w.patch(under, org.GroupPatch{Parent: &w.top}))
	w.sent(w.sender, under, "for the one above")
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM team_mail WHERE via_contact = $1`, w.cy.String()))
	w.names(w.team, w.cy.String())
	require.NoError(t, w.answer(w.cy, w.sent(w.sender, w.team, "to cy"), "from cy"))
	w.names(w.team, w.sender.String())
	require.NoError(t, w.answer(w.sender, w.sent(w.cy, w.team, "from cy"), "to cy"))
	w.sent(w.cy, w.team, "waits")
	w.sent(w.registered, w.team, "a bot's")
	require.NoError(t, w.users.Delete(ctx, w.cy))
	assert.Equal(t, []string{"a bot's"}, w.reads(w.sender))
	mine, err := w.mail.Replies(ctx, w.sender, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, "from cy", mine[0].Body)
	assert.Empty(t, mine[0].By.GRN)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM team_mail WHERE $1 IN (writer_grn, for_grn, holder_grn, via_contact)`, w.cy.String()))
	assert.Equal(t, []string{"for the one above"}, w.reads(w.admin), "whom it had received for is gone")

	w.exec(t, `DELETE FROM registered_bots WHERE grn = $1`, w.registered.String())
	assert.Empty(t, w.reads(w.sender))
	w.sent(w.second, w.team, "another bot's")
	w.exec(t, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.second.Identifier)
	assert.Empty(t, w.reads(w.sender))
}

// TestTeamMail_ADeletedBotIsNamedInNothingItReceived has a bot of each
// kind hold a piece that it received for the team beneath the one that
// names it, and go.
func TestTeamMail_ADeletedBotIsNamedInNothingItReceived(t *testing.T) {
	w := newTeamMailWorld(t, "tmbotgone")
	named := func() int {
		return w.count(t, `SELECT count(holder_grn) + count(held_at) + count(via_contact) FROM team_mail WHERE org_grn = $1`, w.org.String())
	}
	for _, bot := range []struct {
		who     grn.GRN
		address string
		remove  string
	}{
		{w.registered, w.seat(), `DELETE FROM registered_bots WHERE grn = 'grn:' || $1 || '/iam/bot/' || $2`},
		{w.declared, w.declared.String(), `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE grn_org(instance_grn) = $1 AND id = $2`},
	} {
		w.names(w.top, bot.address)
		require.NoError(t, w.take(bot.who, w.sent(w.cy, w.team, "held by "+bot.address)))
		require.Equal(t, 3, named())
		w.exec(t, bot.remove, w.org.Identifier, bot.who.Identifier)
		assert.Zero(t, named(), bot.address)
	}
	assert.Len(t, w.reads(w.admin), 2, "the mail waits for who receives now")
}

// TestTeamMail_WaitingMailOfABotIsPaged holds the pages a bot's own
// mail has had since a team's is among it.
func TestTeamMail_WaitingMailOfABotIsPaged(t *testing.T) {
	ctx := context.Background()
	w := newTeamMailWorld(t, "tmpage")
	want := []string{}
	for i := range 5 {
		m, err := w.store.Send(ctx, w.registered, w.cy, fmt.Sprint(i))
		require.NoError(t, err)
		want = append(want, m.ID)
	}
	got, at := []string{}, listfilter.Cursor{}
	for {
		page, err := w.store.Waiting(ctx, w.registered, listfilter.Filter{Limit: 2, After: at})
		require.NoError(t, err)
		for _, m := range page {
			got, at = append(got, m.ID), listfilter.At(m.CreatedAt, m.ID)
		}
		if len(page) < 2 {
			break
		}
	}
	assert.Equal(t, want, got)
	_, err := w.store.Waiting(ctx, w.registered, listfilter.Filter{Limit: 2, After: listfilter.Cursor{Key: "x", ID: "y"}})
	assert.ErrorIs(t, err, listfilter.ErrToken)
}

// TestTeamMailRoutes_SayWhoReceivesOnTheTeam reads a team, and sends to
// it, through the routes: who receives is the same in both, and unsaid
// where a team on the way is not the caller's to read.
func TestTeamMailRoutes_SayWhoReceivesOnTheTeam(t *testing.T) {
	ctx := context.Background()
	s := newListStack(t)
	for _, name := range []string{"eng", "ops"} {
		require.NoError(t, s.orgs.CreateGroup(ctx, org.NewGroup(grn.New("acme", "group", name), name, s.acme)))
	}
	ops, eng := grn.New("acme", "group", "ops"), grn.New("acme", "group", "eng")
	require.NoError(t, s.orgs.AddGroupMember(ctx, ops, s.danGRN))
	dan := s.danGRN.String()
	_, err := s.orgs.UpdateGroup(ctx, ops, org.GroupPatch{Contact: &dan})
	require.NoError(t, err)
	_, err = s.orgs.UpdateGroup(ctx, eng, org.GroupPatch{Parent: &ops})
	require.NoError(t, err)
	said := func(method, path, body string) *string {
		t.Helper()
		status, answered := s.send(t, method, "/v1/orgs/acme/groups/eng"+path, body, s.ada)
		require.Less(t, status, 300, answered)
		var got struct {
			ReceivedBy *struct {
				ID string `json:"id"`
			} `json:"receivedBy"`
		}
		require.NoError(t, json.Unmarshal([]byte(answered), &got))
		if got.ReceivedBy == nil {
			return nil
		}
		return &got.ReceivedBy.ID
	}
	want := ops.String()
	assert.Equal(t, &want, said("GET", "", ""))
	assert.Equal(t, &want, said("POST", "/mail", `{"body":"Ship it?"}`))
	s.decisions.forbidOn(s.adaGRN, org.ActionGroupRead, ops)
	assert.Nil(t, said("GET", "", ""))
	assert.Nil(t, said("POST", "/mail", `{"body":"Ship it?"}`))
	status, body := s.send(t, "GET", "/v1/me/team-mail", "", s.dan)
	require.Equal(t, 200, status, body)
	assert.Contains(t, body, "Ship it?")
	status, body = s.send(t, "GET", "/v1/me/team-mail", "", s.ada)
	require.Equal(t, 200, status, body)
	assert.NotContains(t, body, "Ship it?")
}
