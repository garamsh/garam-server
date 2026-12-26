package integration_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// breakMail changes a byte of the sealed body of a piece of mail.
func breakMail(t *testing.T, w registrationWorld, table, id string) {
	t.Helper()
	execSQL(t, w.pool, `UPDATE `+table+` SET body_sealed = set_byte(body_sealed, 20, get_byte(body_sealed, 20) # 1) WHERE id = $1`, id)
}

// mailBodies are the bodies of mail by identifier.
func mailBodies(mail []registration.Mail) map[string]string {
	out := map[string]string{}
	for _, m := range mail {
		out[m.ID] = m.Body
	}
	return out
}

// TestMailSealing_AMixOfPlainAndSealedMailReadsAsOne follows mail to a
// bot, between bots, back to a person and at a seat. None is in
// plaintext, and each reads as it was written while its row is sealed,
// written back, and beside one in the other form.
func TestMailSealing_AMixOfPlainAndSealedMailReadsAsOne(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "sealmail")
	docs := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	made := w.make(t)
	other, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	bot := w.fill(t, w.ask(t, other, w.owner), w.owner).Bot

	want := map[string]string{}
	write := func(form string) {
		t.Helper()
		in, err := w.store.Send(ctx, bot, w.sender, secret+" to a bot "+form)
		require.NoError(t, err)
		out, err := w.store.Reply(ctx, bot, in.ID, secret+" back "+form)
		require.NoError(t, err)
		assert.Equal(t, secret+" back "+form, out.Body)
		left, err := w.seats.Leave(ctx, w.org, made.GRN, w.sender, secret+" at a seat "+form)
		require.NoError(t, err)
		want[in.ID], want[out.ID], want[left.ID] = in.Body, out.Body, left.Body
		assert.Equal(t, secret+" at a seat "+form, left.Body)
	}
	read := func() map[string]string {
		t.Helper()
		waiting, err := w.store.Waiting(ctx, bot, listfilter.Filter{})
		require.NoError(t, err)
		replies, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
		require.NoError(t, err)
		got := mailBodies(append(waiting, replies...))
		for _, m := range waiting {
			held, err := w.store.Held(ctx, bot, m.ID)
			require.NoError(t, err)
			assert.Equal(t, m, held)
		}
		left, err := w.seats.Left(ctx, w.org, w.sender, listfilter.Filter{})
		require.NoError(t, err)
		for _, m := range left {
			got[m.ID] = m.Body
		}
		return got
	}
	write("one")
	assert.Empty(t, found(t, w.pool, secret))
	assert.Equal(t, want, read())
	require.NoError(t, docs.Unseal(ctx))
	assert.ElementsMatch(t, []string{"registered_bot_mail", "bot_seat_mail"}, found(t, w.pool, secret))
	write("two")
	assert.Equal(t, 1, underVersion(t, w.pool, "bot_seat_mail", 0))
	assert.Equal(t, 2, underVersion(t, w.pool, "registered_bot_mail", 0))
	assert.Equal(t, want, read())
	require.NoError(t, docs.Seal(ctx))
	assert.Empty(t, found(t, w.pool, secret))
	assert.Equal(t, want, read())
}

// TestMailSealing_ADeletedSeatTellsHowEachPieceBegan deletes a seat with
// sealed mail at it. Each writer reads the first 200 characters of what
// they wrote, whatever bytes those take, and of a piece that does not
// open that it was not delivered.
func TestMailSealing_ADeletedSeatTellsHowEachPieceBegan(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "sealgone")
	made := w.make(t)
	other, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	writer := w.fill(t, w.ask(t, other, w.owner), w.owner).Bot
	long := strings.Repeat("가나🙂다", 60)
	leave := func(by grn.GRN, body string) string {
		t.Helper()
		m, err := w.seats.Leave(ctx, w.org, made.GRN, by, body)
		require.NoError(t, err)
		return m.ID
	}
	leave(w.sender, long)
	leave(writer, "short")
	broken := leave(w.sender, secret)
	breakMail(t, w.registrationWorld, "bot_seat_mail", broken)
	require.NoError(t, w.seats.Delete(ctx, w.org, made.GRN, w.admin, 1, grn.GRN{}))

	const notice = "What was written to this seat was not delivered: the seat was deleted while no bot was in it. " +
		"Write to somebody else in the organization if it still needs an answer."
	told := func(who grn.GRN) []string {
		t.Helper()
		mail, err := w.store.Replies(ctx, who, listfilter.Filter{})
		require.NoError(t, err)
		out := []string{}
		for _, m := range mail {
			assert.Equal(t, made.GRN, m.Bot)
			out = append(out, m.Body)
		}
		return out
	}
	assert.ElementsMatch(t, []string{notice + "\n\nIt began: " + strings.Repeat("가나🙂다", 50), notice}, told(w.sender))
	assert.Equal(t, []string{`Your bot "Other" wrote to this seat. ` + notice + "\n\nIt began: short"}, told(w.owner))
	assert.Equal(t, 3, w.count(t, `SELECT count(*) FROM registered_bot_mail`))
	assert.Zero(t, underVersion(t, w.pool, "registered_bot_mail", 0), "a notice is sealed as what it tells of was")
	assert.Zero(t, w.count(t, `SELECT count(*) FROM bot_seat_mail`))
}

// TestMailSealing_OneThatDoesNotOpenHoldsBackNoOther breaks one piece of
// each kind: it reads as empty, in its place among the others.
func TestMailSealing_OneThatDoesNotOpenHoldsBackNoOther(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "sealbroken")
	made := w.make(t)
	other, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	bot := w.fill(t, w.ask(t, other, w.owner), w.owner).Bot
	in, out, left := map[string]string{}, map[string]string{}, map[string]string{}
	for _, body := range []string{"whole", ""} {
		m, err := w.store.Send(ctx, bot, w.sender, "in")
		require.NoError(t, err)
		answer, err := w.store.Reply(ctx, bot, m.ID, "out")
		require.NoError(t, err)
		at, err := w.seats.Leave(ctx, w.org, made.GRN, w.sender, "left")
		require.NoError(t, err)
		if body == "" {
			breakMail(t, w.registrationWorld, "registered_bot_mail", m.ID)
			breakMail(t, w.registrationWorld, "registered_bot_mail", answer.ID)
			breakMail(t, w.registrationWorld, "bot_seat_mail", at.ID)
			in[m.ID], out[answer.ID], left[at.ID] = "", "", ""
			continue
		}
		in[m.ID], out[answer.ID], left[at.ID] = "in", "out", "left"
	}
	waiting, err := w.store.Waiting(ctx, bot, listfilter.Filter{})
	require.NoError(t, err)
	assert.Equal(t, in, mailBodies(waiting))
	replies, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Equal(t, out, mailBodies(replies))
	there, err := w.seats.Left(ctx, w.org, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	got := map[string]string{}
	for _, m := range there {
		got[m.ID] = m.Body
	}
	assert.Equal(t, left, got)
}

// TestMailSealing_WithoutItsKeyNothingIsStoredOrDeleted works under a
// root key that opens nothing: mail is neither stored nor shown as
// empty, and a seat with mail at it stays.
func TestMailSealing_WithoutItsKeyNothingIsStoredOrDeleted(t *testing.T) {
	ctx := context.Background()
	w := newSeatWorld(t, "sealnokey")
	made := w.make(t)
	other, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: "Other", Instructions: "x"}})
	require.NoError(t, err)
	bot := w.fill(t, w.ask(t, other, w.owner), w.owner).Bot
	in, err := w.store.Send(ctx, bot, w.sender, "in")
	require.NoError(t, err)
	_, err = w.seats.Leave(ctx, w.org, made.GRN, w.sender, "left")
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE cowork_space_keys SET wrapped = left(wrapped, -8) || 'AAAAAAA=' WHERE owner_grn = $1`, w.org.String())

	mail, seats := registrationpg.New(w.pool, keySpace(t, w.pool)), seatpg.New(w.pool, keySpace(t, w.pool))
	for name, do := range map[string]func() error{
		"send":    func() error { _, err := mail.Send(ctx, bot, w.sender, "more"); return err },
		"reply":   func() error { _, err := mail.Reply(ctx, bot, in.ID, "out"); return err },
		"waiting": func() error { _, err := mail.Waiting(ctx, bot, listfilter.Filter{}); return err },
		"leave":   func() error { _, err := seats.Leave(ctx, w.org, made.GRN, w.sender, "more"); return err },
		"left":    func() error { _, err := seats.Left(ctx, w.org, w.sender, listfilter.Filter{}); return err },
		"delete":  func() error { return seats.Delete(ctx, w.org, made.GRN, w.admin, 1, grn.GRN{}) },
	} {
		err := do()
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", name, err)
	}
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM registered_bot_mail`))
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM bot_seat_mail`))
	assert.Equal(t, 2, w.count(t, `SELECT count(*) FROM bot_seats`))
}

// TestMailSealing_AnswersFromTwoOrganizationsAreReadTogether reads the
// replies of a person whose bots are in two organizations, each under
// its own key. Mail to an organization that is not there finds no bot.
func TestMailSealing_AnswersFromTwoOrganizationsAreReadTogether(t *testing.T) {
	ctx := t.Context()
	w := newMailWorld(t, "sealtwo")
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(grnOf("org", "sealtwo-other"), w.sender, org.RoleMember)))
	want := map[string]string{}
	for _, bot := range []grn.GRN{w.registered, w.foreign} {
		in, err := w.store.Send(ctx, bot, w.sender, "in")
		require.NoError(t, err)
		out, err := w.store.Reply(ctx, bot, in.ID, "from "+bot.Organization)
		require.NoError(t, err)
		want[out.ID] = out.Body
	}
	replies, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	assert.Equal(t, want, mailBodies(replies))
	assert.Equal(t, 2, w.count(t, `SELECT count(DISTINCT owner_grn) FROM cowork_space_keys`))

	_, err = w.store.Send(ctx, grn.New("nowhere", "bot", "nobody"), w.sender, "in")
	require.ErrorIs(t, err, registration.ErrBotNotFound)
}
