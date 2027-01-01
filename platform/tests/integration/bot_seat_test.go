package integration_test

import (
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// seatWorld is an organization with an administrator and two members.
type seatWorld struct {
	registrationWorld
	seats *seatpg.Store
	admin grn.GRN
}

func newSeatWorld(t testing.TB, name string) seatWorld {
	t.Helper()
	w := seatWorld{registrationWorld: newRegistrationWorld(t, name), admin: grnOf("user", name+"-admin")}
	w.seats = seatpg.New(w.pool, keySpace(t, w.pool))
	require.NoError(t, w.users.Create(t.Context(), user.New(w.admin, "Cho")))
	require.NoError(t, w.orgs.AddMember(t.Context(), org.NewMembership(w.org, w.admin, org.RoleOwner)))
	return w
}

var (
	seatTerms = seat.Terms{Name: "Reviewer", Job: "Reads pull requests", Instructions: "Read each one."}
	laptop    = seat.PC{ID: "pc-laptop", Name: "Ada's laptop"}
	tower     = seat.PC{ID: "pc-tower", Name: "Ada's tower"}
)

func acceptance(version int, pc seat.PC) seat.Acceptance {
	return seat.Acceptance{
		Version: version, PC: pc, Isolation: registration.IsolationIsolated, AI: &registration.AI{Engine: "claude-code", Model: "claude-opus-5-6"},
	}
}

func (w seatWorld) make(t testing.TB) seat.Seat {
	t.Helper()
	s, err := w.seats.Create(t.Context(), w.org, w.admin, seat.Draft{Terms: seatTerms, InstructionsShown: true})
	require.NoError(t, err)
	return s
}

func (w seatWorld) ask(t testing.TB, s seat.Seat, member grn.GRN) seat.Seat {
	t.Helper()
	asked, err := w.seats.Ask(t.Context(), w.org, s.GRN, w.admin, member, s.Last.Number, nil)
	require.NoError(t, err)
	require.Equal(t, seat.Asked, asked.State)
	return asked
}

func (w seatWorld) fill(t testing.TB, asked seat.Seat, member grn.GRN) seat.Mine {
	t.Helper()
	m, err := w.seats.Accept(t.Context(), w.org, member, asked.Request.ID, acceptance(asked.Last.Number, laptop))
	require.NoError(t, err)
	require.Equal(t, seat.MyFilled, m.State)
	return m
}

func (w seatWorld) mine(t testing.TB, member grn.GRN) []seat.Mine {
	t.Helper()
	out, err := w.seats.Mine(t.Context(), member, listfilter.Filter{})
	require.NoError(t, err)
	return out
}

func (w seatWorld) count(t testing.TB, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, w.pool.QueryRow(t.Context(), query, args...).Scan(&n))
	return n
}

// TestBotSeat_BothWaysEndInOneSeatAndOneRegistration holds ADR-0393
// decision 3: whichever side begins, the member's acceptance makes the
// one bot, and an approval makes none.
func TestBotSeat_BothWaysEndInOneSeatAndOneRegistration(t *testing.T) {
	ctx := t.Context()
	for name, begin := range map[string]func(t *testing.T, w seatWorld) seat.Seat{
		"the organization asks": func(t *testing.T, w seatWorld) seat.Seat { return w.ask(t, w.make(t), w.owner) },
		"a member applies for an open seat": func(t *testing.T, w seatWorld) seat.Seat {
			m, err := w.seats.Apply(ctx, w.org, w.make(t).GRN, w.owner, 1)
			require.NoError(t, err)
			return approveSeat(t, w, m)
		},
		"a member applies for a new seat": func(t *testing.T, w seatWorld) seat.Seat {
			m, err := w.seats.ApplyNew(ctx, w.org, w.owner, seatTerms)
			require.NoError(t, err)
			return approveSeat(t, w, m)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSeatWorld(t, "seatways")
			asked := begin(t, w)
			assert.Zero(t, w.count(t, `SELECT count(*) FROM registered_bots WHERE org_grn = $1`, w.org.String()), "nothing but an acceptance makes a bot")
			require.NotNil(t, asked.Request)
			assert.Equal(t, seat.ByOrganization, asked.Request.By)
			assert.Equal(t, w.owner, asked.Request.Member.GRN)
			require.NotNil(t, asked.Keeper)
			assert.Equal(t, w.admin, asked.Keeper.GRN)

			mine := w.fill(t, asked, w.owner)
			assert.Equal(t, asked.GRN, mine.Seat)
			require.NotNil(t, mine.PC)
			assert.Equal(t, laptop, *mine.PC)

			s, err := w.seats.Get(ctx, w.org, asked.GRN)
			require.NoError(t, err)
			require.NotNil(t, s.Bot)
			assert.Equal(t, mine.Bot, s.Bot.GRN)
			assert.Equal(t, "claude-code", s.Bot.AI.Engine)
			assert.Nil(t, s.Request)
			b, err := w.store.Get(ctx, mine.Bot)
			require.NoError(t, err)
			assert.Equal(t, registration.StateActive, b.State)
			assert.Equal(t, []string{"Reviewer", "Reads pull requests", "Read each one.", s.GRN.String()}, []string{b.Name, b.Job, b.Soul, b.Seat})
			assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM bot_seats WHERE org_grn = $1`, w.org.String()))
			assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM registered_bots WHERE org_grn = $1`, w.org.String()))
		})
	}
}

func approveSeat(t testing.TB, w seatWorld, applied seat.Mine) seat.Seat {
	t.Helper()
	require.Equal(t, seat.MyApplied, applied.State)
	s, err := w.seats.Approve(t.Context(), w.org, w.admin, applied.Request.ID, applied.Last.Number, nil)
	require.NoError(t, err)
	require.Equal(t, seat.Asked, s.State)
	require.NotEqual(t, applied.Request.ID, s.Request.ID, "an approval opens a request of its own")
	return s
}

// TestBotSeat_OfTwoPCsOneFillsIt holds that an acceptance is good once:
// of two PCs one makes the bot, and the one that did is answered the
// same when it asks again.
func TestBotSeat_OfTwoPCsOneFillsIt(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatpcs")
	asked := w.ask(t, w.make(t), w.owner)
	var wg sync.WaitGroup
	errs, pcs := make([]error, 2), []seat.PC{laptop, tower}
	for i, pc := range pcs {
		wg.Go(func() { _, errs[i] = w.seats.Accept(ctx, w.org, w.owner, asked.Request.ID, acceptance(1, pc)) })
	}
	wg.Wait()
	won, lost := 0, 1
	if errs[0] != nil {
		won, lost = 1, 0
	}
	require.NoError(t, errs[won])
	require.ErrorIs(t, errs[lost], seat.ErrChanged)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM registered_bots WHERE org_grn = $1`, w.org.String()))

	again, err := w.seats.Accept(ctx, w.org, w.owner, asked.Request.ID, acceptance(1, pcs[won]))
	require.NoError(t, err, "sent again by the PC that filled it")
	assert.Equal(t, seat.MyFilled, again.State)
	require.NoError(t, w.seats.Remove(ctx, w.org, asked.GRN, w.admin, again.Bot))
	again, err = w.seats.Accept(ctx, w.org, w.owner, asked.Request.ID, acceptance(1, pcs[won]))
	require.NoError(t, err)
	assert.Equal(t, seat.MyRemoved, again.State, "the seat is answered as it is now")
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM registered_bots WHERE org_grn = $1`, w.org.String()))
}

// TestBotSeat_AnAnswerIsToWhatWasRead holds that no answer reaches a
// request, a version or a bot but the one its caller read.
func TestBotSeat_AnAnswerIsToWhatWasRead(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatread")
	made := w.make(t)
	_, err := w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.owner, 2, nil)
	require.ErrorIs(t, err, seat.ErrChanged)
	first := w.ask(t, made, w.owner)
	_, err = w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.sender, 1, nil)
	require.ErrorIs(t, err, seat.ErrState, "one is asked at a time")
	_, err = w.seats.Accept(ctx, w.org, w.sender, first.Request.ID, acceptance(1, laptop))
	require.ErrorIs(t, err, seat.ErrRequestNotFound, "another's request is not there")
	require.ErrorIs(t, w.seats.Decline(ctx, w.org, w.sender, first.Request.ID, 1), seat.ErrRequestNotFound)
	require.ErrorIs(t, w.seats.Withdraw(ctx, w.org, w.owner, first.Request.ID, 1), seat.ErrState, "a request is not an application")

	bot := w.fill(t, first, w.owner).Bot
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.admin, bot))
	second := w.ask(t, made, w.owner)
	_, err = w.seats.Accept(ctx, w.org, w.owner, first.Request.ID, acceptance(1, tower))
	require.ErrorIs(t, err, seat.ErrChanged, "an old acceptance answers no later request of the same version")
	changed, err := w.seats.ChangeTerms(ctx, w.org, made.GRN, w.admin, 1, seat.Terms{Name: "Reader", Instructions: "Read two."})
	require.NoError(t, err)
	assert.Equal(t, 2, changed.Request.Version, "a live request goes on with the new version")
	_, err = w.seats.Accept(ctx, w.org, w.owner, second.Request.ID, acceptance(1, laptop))
	require.ErrorIs(t, err, seat.ErrChanged, "nor one to the version before")
	require.ErrorIs(t, w.seats.TakeBack(ctx, w.org, w.admin, second.Request.ID, 1), seat.ErrChanged)
	require.NoError(t, w.seats.TakeBack(ctx, w.org, w.admin, second.Request.ID, 2))
	require.ErrorIs(t, w.seats.TakeBack(ctx, w.org, w.admin, second.Request.ID, 2), seat.ErrChanged)

	applied, err := w.seats.Apply(ctx, w.org, made.GRN, w.sender, 2)
	require.NoError(t, err)
	_, err = w.seats.Accept(ctx, w.org, w.sender, applied.Request.ID, acceptance(2, laptop))
	require.ErrorIs(t, err, seat.ErrState, "an application that is not approved is not accepted")
	require.NoError(t, w.seats.Withdraw(ctx, w.org, w.sender, applied.Request.ID, 2))
	_, err = w.seats.Approve(ctx, w.org, w.admin, applied.Request.ID, 2, nil)
	require.ErrorIs(t, err, seat.ErrChanged, "one that was withdrawn is not approved")

	next := w.fill(t, w.ask(t, changed, w.sender), w.sender).Bot
	require.ErrorIs(t, w.seats.Remove(ctx, w.org, made.GRN, w.admin, bot), seat.ErrChanged, "removing the last bot takes out no other")
	require.ErrorIs(t, w.seats.Delete(ctx, w.org, made.GRN, w.admin, 2, grn.GRN{}), seat.ErrChanged, "a bot the caller did not name")
	require.ErrorIs(t, w.seats.Delete(ctx, w.org, made.GRN, w.admin, 1, next), seat.ErrChanged)
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.sender, next))
	require.NoError(t, w.seats.Remove(ctx, w.org, made.GRN, w.sender, next), "taken out already")
}

// TestBotSeat_NewTermsWaitForTheOwner holds that a bot goes on with the
// version its owner accepted until they accept another.
func TestBotSeat_NewTermsWaitForTheOwner(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatterms")
	made := w.make(t)
	bot := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	next := seat.Terms{Name: "Reader", Job: "Reads", Instructions: "Read two."}
	_, err := w.seats.ChangeTerms(ctx, w.org, made.GRN, w.admin, 1, next)
	require.NoError(t, err)
	b, err := w.store.Get(ctx, bot)
	require.NoError(t, err)
	assert.Equal(t, "Read each one.", b.Soul, "the version before is the bot's until then")
	mine := w.mine(t, w.owner)
	require.Len(t, mine, 1)
	assert.Equal(t, next, mine[0].Last.Terms)
	require.NotNil(t, mine[0].Accepted)
	assert.Equal(t, seatTerms, mine[0].Accepted.Terms)

	_, err = w.seats.AnswerTerms(ctx, w.org, made.GRN, w.sender, 2, true)
	require.ErrorIs(t, err, seat.ErrNotOwner)
	_, err = w.seats.AnswerTerms(ctx, w.org, made.GRN, w.owner, 1, true)
	require.ErrorIs(t, err, seat.ErrChanged)
	declined, err := w.seats.AnswerTerms(ctx, w.org, made.GRN, w.owner, 2, false)
	require.NoError(t, err)
	assert.Equal(t, 2, declined.Declined)
	accepted, err := w.seats.AnswerTerms(ctx, w.org, made.GRN, w.owner, 2, true)
	require.NoError(t, err, "one that was declined may be accepted after all")
	assert.Zero(t, accepted.Declined)
	assert.Nil(t, accepted.Accepted)
	_, err = w.seats.AnswerTerms(ctx, w.org, made.GRN, w.owner, 2, false)
	require.ErrorIs(t, err, seat.ErrState)
	b, err = w.store.Get(ctx, bot)
	require.NoError(t, err)
	assert.Equal(t, []string{"Reader", "Reads", "Read two."}, []string{b.Name, b.Job, b.Soul})
	assert.Equal(t, 2, b.SoulVersion)

	_, err = w.seats.MoveTo(ctx, w.org, made.GRN, w.owner, bot, tower.ID, tower)
	require.NoError(t, err2(w.seats.MoveTo(ctx, w.org, made.GRN, w.owner, bot, "", laptop)), "it is on that PC already")
	require.ErrorIs(t, err, seat.ErrChanged, "the seat names another PC than the caller read")
	moved, err := w.seats.MoveTo(ctx, w.org, made.GRN, w.owner, bot, laptop.ID, tower)
	require.NoError(t, err)
	assert.Equal(t, tower, *moved.PC)
}

func err2[T any](_ T, err error) error { return err }

// TestBotSeat_InstructionsOpenByOneStepAlone holds ADR-0393 decision 4:
// what a member wrote is shown to members by Change and by nothing
// else, and an application opens no instructions.
func TestBotSeat_InstructionsOpenByOneStepAlone(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatshown")
	written, err := w.seats.ApplyNew(ctx, w.org, w.owner, seatTerms)
	require.NoError(t, err)
	assert.False(t, written.Last.Hidden, "who wrote them reads them")
	bot := w.fill(t, approveSeat(t, w, written), w.owner).Bot
	require.NoError(t, w.seats.Remove(ctx, w.org, written.Seat, w.owner, bot))
	s, err := w.seats.Get(ctx, w.org, written.Seat)
	require.NoError(t, err)
	assert.Equal(t, seat.Open, s.State)
	assert.False(t, s.InstructionsShown, "the seat of an application shows no instructions once it is open")
	s, err = w.seats.ChangeTerms(ctx, w.org, s.GRN, w.admin, 1, seat.Terms{Name: "Reader", Instructions: "Edited."})
	require.NoError(t, err)
	assert.False(t, s.InstructionsShown, "nor after an administrator's edit")

	applied, err := w.seats.Apply(ctx, w.org, s.GRN, w.sender, 2)
	require.NoError(t, err)
	assert.True(t, applied.Last.Hidden)
	assert.Empty(t, applied.Last.Instructions)
	mine := w.mine(t, w.sender)
	require.Len(t, mine, 1)
	assert.Empty(t, mine[0].Last.Instructions)
	approveSeat(t, w, applied)
	mine = w.mine(t, w.sender)
	require.Len(t, mine, 1)
	assert.Equal(t, "Edited.", mine[0].Last.Instructions, "who is asked reads them whole")
	assert.False(t, mine[0].Last.Hidden)

	shown := true
	s, err = w.seats.Change(ctx, w.org, s.GRN, w.admin, seat.Patch{InstructionsShown: &shown})
	require.NoError(t, err)
	assert.True(t, s.InstructionsShown)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM bot_seat_moves WHERE seat_grn = $1 AND what = 'shown'`, s.GRN.String()))
}

// TestBotSeat_ADeclinedApplicationLeavesNoText holds that the terms of a
// new seat go with the application that made it, however it ends, and
// that an open seat somebody applied for stays.
func TestBotSeat_ADeclinedApplicationLeavesNoText(t *testing.T) {
	ctx := t.Context()
	const words = "nobody else reads this sentence"
	for name, end := range map[string]func(w seatWorld, request string) error{
		"declined":  func(w seatWorld, id string) error { return w.seats.DeclineApplication(ctx, w.org, w.admin, id, 1) },
		"withdrawn": func(w seatWorld, id string) error { return w.seats.Withdraw(ctx, w.org, w.owner, id, 1) },
		"left":      func(w seatWorld, _ string) error { return w.orgs.RemoveMember(ctx, w.org, w.owner, "") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newSeatWorld(t, "seattext")
			m, err := w.seats.ApplyNew(ctx, w.org, w.owner, seat.Terms{Name: "Diary", Job: words, Instructions: words})
			require.NoError(t, err)
			require.NoError(t, end(w, m.Request.ID))
			_, err = w.seats.Get(ctx, w.org, m.Seat)
			require.ErrorIs(t, err, seat.ErrNotFound)
			rows, err := w.pool.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`)
			require.NoError(t, err)
			var tables []string
			for rows.Next() {
				var name string
				require.NoError(t, rows.Scan(&name))
				tables = append(tables, name)
			}
			require.NoError(t, rows.Err())
			require.Contains(t, tables, "bot_seat_terms")
			for _, table := range tables {
				assert.Zero(t, w.count(t, `SELECT count(*) FROM "`+table+`" r WHERE r::text LIKE '%' || $1 || '%'`, words), "in %s", table)
			}
			assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM bot_seat_moves WHERE seat_grn = $1 AND what <> 'applied'`, m.Seat.String()), "that it was declined stays")
		})
	}
	w := newSeatWorld(t, "seatstays")
	made := w.make(t)
	m, err := w.seats.Apply(ctx, w.org, made.GRN, w.owner, 1)
	require.NoError(t, err)
	require.NoError(t, w.seats.DeclineApplication(ctx, w.org, w.admin, m.Request.ID, 1))
	s, err := w.seats.Get(ctx, w.org, made.GRN)
	require.NoError(t, err)
	assert.Equal(t, seat.Open, s.State)
}

// TestBotSeat_ASuspendedMemberTakesNoStep holds decision 4's last line,
// and that nobody asks one.
func TestBotSeat_ASuspendedMemberTakesNoStep(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatsusp")
	made, open := w.make(t), w.make(t)
	filled := w.fill(t, w.ask(t, made, w.owner), w.owner)
	asked := w.ask(t, w.make(t), w.owner)
	applied, err := w.seats.Apply(ctx, w.org, w.make(t).GRN, w.owner, 1)
	require.NoError(t, err)
	_, err = w.seats.ChangeTerms(ctx, w.org, made.GRN, w.admin, 1, seat.Terms{Name: "R", Instructions: "S"})
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
	for name, step := range map[string]func() error{
		"ask": func() error { return err2(w.seats.Ask(ctx, w.org, open.GRN, w.admin, w.owner, 1, nil)) },
		"accept": func() error {
			return err2(w.seats.Accept(ctx, w.org, w.owner, asked.Request.ID, acceptance(1, laptop)))
		},
		"decline":      func() error { return w.seats.Decline(ctx, w.org, w.owner, asked.Request.ID, 1) },
		"apply":        func() error { return err2(w.seats.Apply(ctx, w.org, open.GRN, w.owner, 1)) },
		"apply anew":   func() error { return err2(w.seats.ApplyNew(ctx, w.org, w.owner, seatTerms)) },
		"withdraw":     func() error { return w.seats.Withdraw(ctx, w.org, w.owner, applied.Request.ID, 1) },
		"approve":      func() error { return err2(w.seats.Approve(ctx, w.org, w.admin, applied.Request.ID, 1, nil)) },
		"answer terms": func() error { return err2(w.seats.AnswerTerms(ctx, w.org, made.GRN, w.owner, 2, true)) },
		"move": func() error {
			return err2(w.seats.MoveTo(ctx, w.org, made.GRN, w.owner, filled.Bot, laptop.ID, tower))
		},
		"keep": func() error { return err2(w.seats.Change(ctx, w.org, open.GRN, w.admin, seat.Patch{Keeper: &w.owner})) },
	} {
		assert.ErrorIs(t, step(), seat.ErrMemberSuspended, name)
	}
	stranger := grnOf("user", "seatsusp-stranger")
	require.NoError(t, w.users.Create(ctx, user.New(stranger, "Eve")))
	assert.ErrorIs(t, err2(w.seats.Ask(ctx, w.org, open.GRN, w.admin, stranger, 1, nil)), seat.ErrMemberUnknown)
	assert.ErrorIs(t, err2(w.seats.Ask(ctx, w.org, open.GRN, w.admin, filled.Bot, 1, nil)), seat.ErrMemberUnknown, "a bot is not asked")
}

// TestBotSeat_LeavingOpensTheSeat holds decision 7: what the member's
// bot had ends with their membership, the seat is open for the next
// one, and who the bot was stays readable.
func TestBotSeat_LeavingOpensTheSeat(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatleave")
	made := w.make(t)
	bot := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	asked := w.ask(t, w.make(t), w.owner)
	team := grn.New(w.org.Identifier, org.ServiceTypeGroup, "seatleave-team")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(team, "Ops", w.org)))
	require.NoError(t, w.orgs.AddGroupMember(ctx, team, bot))
	c := registrationCredential(t, w.registrationWorld, bot)
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, ""))

	for _, address := range []grn.GRN{made.GRN, asked.GRN} {
		s, err := w.seats.Get(ctx, w.org, address)
		require.NoError(t, err)
		assert.Equal(t, seat.Open, s.State)
		assert.Nil(t, s.Request)
	}
	assert.Equal(t, 2, w.count(t, `SELECT count(*) FROM bot_seat_moves WHERE org_grn = $1 AND what = 'left' AND by_grn IS NULL`, w.org.String()),
		"nobody is said to have done it: they may have been taken out")
	b, err := w.store.Get(ctx, bot)
	require.NoError(t, err)
	assert.Equal(t, registration.StateEnded, b.State)
	assert.Equal(t, "Reviewer", b.Name)
	_, err = w.store.Authenticate(ctx, c.Hash)
	assert.ErrorIs(t, err, registration.ErrCredentialInvalid)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM group_members WHERE member_grn = $1`, bot.String()))
	var worker bool
	var owner *string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT worker, owner FROM policy_bot_link_state($1)`, bot.String()).Scan(&worker, &owner))
	assert.False(t, worker)
	assert.Nil(t, owner, "who left holds nothing of the bot")
	mine := w.mine(t, w.owner)
	require.Len(t, mine, 1, "and is told that the bot was taken out")
	assert.Equal(t, seat.MyRemoved, mine[0].State)
	assert.Equal(t, seatTerms, mine[0].Last.Terms)
	assert.Empty(t, mine[0].Teams)
	next := w.fill(t, w.ask(t, made, w.sender), w.sender)
	assert.NotEqual(t, bot, next.Bot, "the next bot is another principal")

	owns, err := w.store.MemoryOwner(ctx, bot)
	require.NoError(t, err)
	assert.Equal(t, w.owner, owns, "whose the memory is does not change")
	// An account's deletion waits for the organization they left too,
	// before it holds a row of theirs.
	held, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.org.String())
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- w.users.Delete(ctx, w.owner) }()
	require.Eventually(t, func() bool {
		return w.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event = 'advisory'`) == 1
	}, 10*time.Second, 10*time.Millisecond)
	_, err = held.Exec(ctx, `SELECT 1 FROM users WHERE grn = $1 FOR UPDATE NOWAIT`, w.owner.String())
	require.NoError(t, err)
	require.NoError(t, held.Commit(ctx))
	require.NoError(t, <-done)
	_, err = w.store.MemoryOwner(ctx, bot)
	assert.ErrorIs(t, err, registration.ErrBotNotFound)
}

// TestBotSeat_ItsAddressIsReadFromTheSeat holds ADR-0394 decision 14:
// one address leads to whichever bot is in the seat, and its place in a
// team stays while it has none.
func TestBotSeat_ItsAddressIsReadFromTheSeat(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seataddress")
	entries, mail := contactpg.New(w.pool, keySpace(t, w.pool)), teammailpg.New(w.pool, keySpace(t, w.pool))
	made := w.make(t)
	team := grn.New(w.org.Identifier, org.ServiceTypeGroup, "seataddress-team")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(team, "Ops", w.org)))
	at := func() contact.Entry {
		t.Helper()
		found, err := entries.Entries(ctx, w.org, contact.Selection{Addresses: []string{made.GRN.String()}})
		require.NoError(t, err)
		require.Len(t, found, 1)
		return found[0]
	}
	teams := func(who string) []contact.Membership {
		t.Helper()
		found, err := entries.Memberships(ctx, w.org, nil, []string{who})
		require.NoError(t, err)
		return found
	}
	receives := func() bool {
		t.Helper()
		return w.count(t, `SELECT count(*) WHERE team_contact_receives($1, $2)`, team.String(), made.GRN.String()) == 1
	}

	assert.True(t, at().Vacant())
	_, err := w.store.InSeat(ctx, made.GRN)
	assert.ErrorIs(t, err, registration.ErrBotNotFound)

	first := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	assert.Equal(t, first.String(), at().GRN)
	assert.Empty(t, teams(first.String()))
	join := func(person grn.GRN) {
		execSQL(t, w.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, team.String(), person.String())
	}
	join(w.owner)
	require.NoError(t, w.orgs.AddGroupMember(ctx, team, first))
	want := []contact.Membership{{Team: team.String(), Address: made.GRN.String()}}
	assert.Equal(t, want, teams(first.String()), "a bot put in a team brings its seat")
	assert.True(t, receives())

	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, w.owner, ""))
	assert.True(t, at().Vacant())
	assert.Equal(t, want, teams(made.GRN.String()), "the seat stays in its team")
	assert.False(t, receives(), "and receives nothing for it")

	second := w.fill(t, w.ask(t, made, w.sender), w.sender).Bot
	assert.Equal(t, second.String(), at().GRN)
	leads, err := w.store.InSeat(ctx, made.GRN)
	require.NoError(t, err)
	assert.Equal(t, second, leads)
	address, err := mail.Address(ctx, second.String())
	require.NoError(t, err)
	assert.Equal(t, made.GRN.String(), address)
	assert.False(t, receives(), "a place in a team is not the next bot's by itself")

	join(w.sender)
	require.NoError(t, w.orgs.AddGroupMember(ctx, team, second))
	assert.True(t, receives())
	require.NoError(t, w.orgs.RemoveGroupMember(ctx, team, second))
	assert.Empty(t, teams(made.GRN.String()), "a bot taken out of a team takes its seat")
	assert.Equal(t, 2, w.count(t, `SELECT count(*) FROM bot_seat_moves WHERE seat_grn = $1 AND what IN ('team_added', 'team_removed') AND by_grn IS NULL AND about_grn = $2`,
		made.GRN.String(), team.String()))
}

// TestBotSeat_TheOperationsOfBeforeKeepTheSeat holds that an app or a
// server that knows no seats leaves none out of step, and that an
// application the organization answered by its seat is not approved by
// them.
func TestBotSeat_TheOperationsOfBeforeKeepTheSeat(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatold")
	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	address, err := grn.Parse(b.Seat)
	require.NoError(t, err)
	assert.Equal(t, "reg-"+address.Identifier, b.GRN.Identifier, "at the address it is written to")
	s, err := w.seats.Get(ctx, w.org, address)
	require.NoError(t, err)
	assert.Equal(t, seat.Applied, s.State)
	assert.False(t, s.InstructionsShown)
	_, err = w.store.ReviseSoul(ctx, b.GRN, "Second.")
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, b.GRN, 1)
	require.ErrorIs(t, err, registration.ErrSoulChanged)
	_, err = w.store.Approve(ctx, b.GRN, 2)
	require.NoError(t, err)
	s, err = w.seats.Get(ctx, w.org, address)
	require.NoError(t, err)
	assert.Equal(t, seat.Filled, s.State)
	assert.Equal(t, b.GRN, s.Bot.GRN)
	assert.Equal(t, "Second.", s.Last.Instructions)
	assert.Nil(t, w.mine(t, w.owner)[0].PC, "no PC has said the bot runs on it")
	require.NoError(t, w.store.End(ctx, b.GRN))
	s, err = w.seats.Get(ctx, w.org, address)
	require.NoError(t, err)
	assert.Equal(t, seat.Open, s.State)

	refused, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	require.NoError(t, w.store.End(ctx, refused.GRN))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM bot_seats WHERE grn = $1`, refused.Seat), "a seat no bot was in goes with its application")

	carried, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	var applied seat.Mine
	for _, m := range w.mine(t, w.owner) {
		if m.Seat.String() == carried.Seat {
			applied = m
		}
	}
	asked := approveSeat(t, w, applied)
	_, err = w.store.Approve(ctx, carried.GRN, 1)
	require.Error(t, err, "the seat answers for it now")
	_, err = w.store.ReviseSoul(ctx, carried.GRN, "Late.")
	require.Error(t, err)
	filled := w.fill(t, asked, w.owner)
	assert.Equal(t, carried.GRN, filled.Bot, "an application of before keeps its GRN")
}

// TestBotSeat_WhatAnAdministratorWrites holds teams, the introduction,
// the keeper, the list and the deletion of a seat.
func TestBotSeat_WhatAnAdministratorWrites(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatadmin")
	ops, dev := grn.New(w.org.Identifier, org.ServiceTypeGroup, "seatadmin-ops"), grn.New(w.org.Identifier, org.ServiceTypeGroup, "seatadmin-dev")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(ops, "Ops", w.org)))
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(dev, "Dev", w.org)))
	made, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seatTerms, About: "Ask it to read.", Teams: []grn.GRN{ops}, Keeper: w.sender})
	require.NoError(t, err)
	assert.Equal(t, "Ask it to read.", made.About)
	assert.Equal(t, w.sender, made.Keeper.GRN)
	assert.Equal(t, []seat.Named{{GRN: ops, Name: "Ops"}}, made.Teams)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM group_members WHERE group_grn = $1`, ops.String()), "a team it is in is no right")
	_, err = w.seats.Change(ctx, w.org, made.GRN, w.admin, seat.Patch{Teams: &[]grn.GRN{grn.New(w.org.Identifier, org.ServiceTypeGroup, "elsewhere")}})
	require.ErrorIs(t, err, seat.ErrTeamUnknown)

	bot := w.fill(t, w.ask(t, made, w.owner), w.owner).Bot
	require.NoError(t, w.orgs.AddGroupMember(ctx, ops, bot))
	none := ""
	changed, err := w.seats.Change(ctx, w.org, made.GRN, w.admin, seat.Patch{Teams: &[]grn.GRN{dev, dev}, About: &none})
	require.NoError(t, err)
	assert.Empty(t, changed.About)
	assert.Equal(t, []seat.Named{{GRN: dev, Name: "Dev"}}, changed.Teams)
	assert.Equal(t, []seat.Named{{GRN: dev, Name: "Dev"}, {GRN: ops, Name: "Ops"}}, changed.TeamsApart)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM group_members WHERE member_grn = $1`, bot.String()), "the bot stays in its own")

	for range 2 {
		_, err = w.seats.Change(ctx, w.org, made.GRN, w.admin, seat.Patch{Keeper: &w.admin, Teams: &[]grn.GRN{dev}})
		require.NoError(t, err)
	}
	rows, err := w.pool.Query(ctx, `SELECT what || ' ' || coalesce(by_grn, '-') || ' ' || about_grn FROM bot_seat_moves WHERE seat_grn = $1 AND about_grn IS NOT NULL ORDER BY id`, made.GRN.String())
	require.NoError(t, err)
	said, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	by := " " + w.admin.String() + " "
	assert.ElementsMatch(t, []string{
		"team_added" + by + ops.String(), "team_added" + by + dev.String(), "team_removed" + by + ops.String(), "keeper_changed" + by + w.admin.String(),
	}, said, "each change is told once, and what changes nothing is not")

	for _, name := range []string{"Alpha", "Zeta"} {
		_, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seat.Terms{Name: name, Instructions: "x"}})
		require.NoError(t, err)
	}
	listed := pagesOf(t, 1, func(f listfilter.Filter) ([]seat.Seat, error) { return w.seats.List(ctx, w.org, f) },
		func(s seat.Seat) listfilter.Cursor { return listfilter.Cursor{Key: s.Last.Name, ID: s.GRN.String()} })
	require.Len(t, listed, 3)
	assert.Equal(t, []string{"Alpha", "Reviewer", "Zeta"}, []string{listed[0].Last.Name, listed[1].Last.Name, listed[2].Last.Name})
	assert.Empty(t, listed[1].Last.Instructions, "a list answers no instructions")

	require.NoError(t, w.seats.Delete(ctx, w.org, made.GRN, w.admin, 1, bot))
	_, err = w.seats.Get(ctx, w.org, made.GRN)
	require.ErrorIs(t, err, seat.ErrNotFound)
	mine := w.mine(t, w.owner)
	require.Len(t, mine, 1)
	assert.Equal(t, seat.MyRemoved, mine[0].State, "its owner reads that the bot was taken out")
}

// TestBotSeat_LeavesEveryTeam holds that an empty list takes a seat out
// of every team it is in, with a bot in it or none.
func TestBotSeat_LeavesEveryTeam(t *testing.T) {
	for name, filled := range map[string]bool{"an open seat": false, "a seat with a bot in it": true} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			w := newSeatWorld(t, "seatteams")
			ops, dev := grn.New(w.org.Identifier, org.ServiceTypeGroup, "seatteams-ops"), grn.New(w.org.Identifier, org.ServiceTypeGroup, "seatteams-dev")
			require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(ops, "Ops", w.org)))
			require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(dev, "Dev", w.org)))
			made, err := w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seatTerms, Teams: []grn.GRN{ops, dev}})
			require.NoError(t, err)
			require.Len(t, made.Teams, 2)
			if filled {
				w.fill(t, w.ask(t, made, w.owner), w.owner)
			}

			changed, err := w.seats.Change(ctx, w.org, made.GRN, w.admin, seat.Patch{Teams: &[]grn.GRN{}})
			require.NoError(t, err)
			assert.Empty(t, changed.Teams)
			assert.Empty(t, changed.TeamsApart)
			assert.Zero(t, w.count(t, `SELECT count(*) FROM bot_seat_teams WHERE seat_grn = $1`, made.GRN.String()))
			assert.Equal(t, 2, w.count(t, `SELECT count(DISTINCT about_grn) FROM bot_seat_moves WHERE seat_grn = $1 AND what = 'team_removed' AND by_grn = $2`,
				made.GRN.String(), w.admin.String()), "each team it left is told")
		})
	}
}

// TestBotSeat_HoldsItsBounds holds the most a member has open and an
// organization holds.
func TestBotSeat_HoldsItsBounds(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seatbounds")
	made := w.make(t)
	for range registration.MaxOpen - 1 {
		_, err := w.seats.ApplyNew(ctx, w.org, w.owner, seatTerms)
		require.NoError(t, err)
	}
	_, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err, "a registration of before counts once")
	require.ErrorIs(t, err2(w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.owner, 1, nil)), registration.ErrTooManyRegistrations)
	require.ErrorIs(t, err2(w.seats.Apply(ctx, w.org, made.GRN, w.owner, 1)), registration.ErrTooManyRegistrations)
	require.NoError(t, err2(w.seats.Ask(ctx, w.org, made.GRN, w.admin, w.sender, 1, nil)))
	execSQL(t, w.pool, `INSERT INTO bot_seats (grn, org_grn, state, version, instructions_shown)
		SELECT 'grn:seatbounds/iam/seat/many' || n, $1, 'open', 1, true FROM generate_series(1, $2) n`, w.org.String(), seat.MaxSeats-2)
	w.make(t)
	require.ErrorIs(t, err2(w.seats.Create(ctx, w.org, w.admin, seat.Draft{Terms: seatTerms})), seat.ErrTooMany)

	// What members apply for takes no seat until it is approved.
	applied, err := w.seats.ApplyNew(ctx, w.org, w.sender, seatTerms)
	require.NoError(t, err)
	require.ErrorIs(t, err2(w.seats.Approve(ctx, w.org, w.admin, applied.Request.ID, 1, nil)), seat.ErrTooMany)
	execSQL(t, w.pool, `DELETE FROM bot_seats WHERE grn = 'grn:seatbounds/iam/seat/many1'`)
	require.NoError(t, err2(w.seats.Approve(ctx, w.org, w.admin, applied.Request.ID, 1, nil)))
	execSQL(t, w.pool, `INSERT INTO bot_seats (grn, org_grn, state, version, instructions_shown, provisional)
		SELECT 'grn:seatbounds/iam/seat/asked' || n, $1, 'applied', 1, false, true FROM generate_series(1, $2) n`, w.org.String(), seat.MaxApplications-registration.MaxOpen)
	require.ErrorIs(t, err2(w.seats.ApplyNew(ctx, w.org, w.sender, seatTerms)), seat.ErrTooManyApplications)
}

// registrationCredential issues bot a credential.
func registrationCredential(t *testing.T, w registrationWorld, bot grn.GRN) registration.Credential {
	t.Helper()
	b, err := w.store.Get(t.Context(), bot)
	require.NoError(t, err)
	return issue(t, w, *b)
}
