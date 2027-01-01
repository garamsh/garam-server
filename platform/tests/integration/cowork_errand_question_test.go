package integration_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// asks has a run ask its owner q. Of a page it asks for, the policy
// service lets every reader read it.
func (w runWorld) asks(word document.ErrandWord, page string, q document.ErrandQuestion) error {
	w.t.Helper()
	var readers *document.ErrandAsked
	if q.Kind == document.ErrandAsksRead {
		about, _ := lets([]string{q.Pages[0].Page})
		readers = &document.ErrandAsked{Lets: about}
	}
	return w.under(word, page, page).AskOwner(context.Background(), w.w.org, q, readers)
}

func (w runWorld) asksToRead(word document.ErrandWord, page, about string) error {
	w.t.Helper()
	return w.asks(word, page, document.ErrandQuestion{
		Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I read it?"}, Pages: []document.ErrandPage{{Page: about}},
	})
}

// asked is what the errand of a page asked its owner last.
func (w runWorld) asked(page string) document.ErrandQuestion {
	w.t.Helper()
	p := w.task(page)
	require.NotNil(w.t, p.Errand)
	require.NoError(w.t, w.store.ReadErrandQuestions(context.Background(), w.w.org, []document.TaskPage{p}))
	require.NotNil(w.t, p.Errand.Question)
	return *p.Errand.Question
}

func (w runWorld) answer(page string, a document.ErrandAnswer) error {
	w.t.Helper()
	return w.store.AnswerOwner(context.Background(), *w.task(page).Errand, w.asked(page).ID, w.laptop, a)
}

// again takes the errand of a page once more, where the policy service
// lets every reader read all, and answers the run and its word.
func (w runWorld) again(page string) (document.ErrandRun, document.ErrandWord) {
	w.t.Helper()
	e := *w.task(page).Errand
	read, err := w.store.ErrandRead(context.Background(), w.w.org, page, e.Bot)
	require.NoError(w.t, err)
	of, _ := lets(read)
	run, err := w.store.TakeErrand(context.Background(), w.bob, e,
		document.ErrandTaker{PC: errandDesk, Session: w.desk, Key: runKey("a"), Asked: document.ErrandAsked{Lets: of}})
	require.NoError(w.t, err)
	return run, w.word(e, run.Errand.Runs, w.desk, runKey("a"))
}

// TestCoworkErrandQuestion_IsAskedOnceAnsweredOnceAndGoesOn holds
// ADR-0395 decision 15 at the store.
func TestCoworkErrandQuestion_IsAskedOnceAnsweredOnceAndGoesOn(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-asks")
	page, e, word := w.taken()
	before := w.task(page).Last.ID
	ask := document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{
		Text: "Which one?", Buttons: []cowork.Button{{Label: "This", Kind: cowork.ButtonPrimary, Note: "the first"}, {Label: "That", Kind: cowork.ButtonDefault}},
	}}
	require.NoError(t, w.asks(word, page, ask))
	assert.Equal(t, cowork.ErrandAsking, w.state(e.ID))
	assert.Equal(t, before, w.task(page).Last.ID, "it is no move")
	assert.Equal(t, cowork.StageYours, w.task(page).Stage(w.bob))
	assert.ErrorIs(t, w.hear(word), document.ErrErrandState, "the run is over")
	assert.ErrorIs(t, w.asks(word, page, ask), document.ErrErrandState)
	got := w.asked(page)
	assert.Equal(t, ask.Asks, got.Asks)
	assert.Nil(t, got.Answer)

	other, _, theirs := w.taken()
	require.NoError(t, w.asks(theirs, other, ask))
	assert.ErrorIs(t, w.store.AnswerOwner(ctx, *w.task(page).Errand, w.asked(other).ID, w.laptop, document.ErrandAnswer{Words: "x"}), document.ErrUnknownErrandQuestion)
	assert.ErrorIs(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}), document.ErrErrandAnswer)
	assert.Equal(t, cowork.ErrandAsking, w.state(e.ID))
	stale := *w.task(page).Errand
	one := 1
	require.NoError(t, w.answer(page, document.ErrandAnswer{Button: &one}))
	assert.Equal(t, cowork.ErrandWaiting, w.state(e.ID))
	assert.Equal(t, &one, w.asked(page).Answer.Button)
	assert.ErrorIs(t, w.store.AnswerOwner(ctx, stale, got.ID, w.laptop, document.ErrandAnswer{Words: "no"}), document.ErrAnswered)
	run, word := w.again(page)
	assert.False(t, run.Fresh, "the same conversation goes on")
	assert.Equal(t, 2, run.Errand.Runs)

	require.NoError(t, w.asks(word, page, document.ErrandQuestion{Kind: document.ErrandHandedBack, HandedBack: &document.ErrandHandBack{Left: "all", Why: "no key"}}))
	back := w.asked(page)
	assert.Equal(t, &document.ErrandHandBack{Left: "all", Why: "no key"}, back.HandedBack)
	held := *w.task(page).Errand
	require.NoError(t, w.store.ReleaseErrand(ctx, w.w.org, w.bob, page))
	assert.ErrorIs(t, w.store.AnswerOwner(ctx, held, back.ID, w.laptop, document.ErrandAnswer{Words: "go on"}), document.ErrErrandOver)
}

// TestCoworkErrandLets_APageIsReadForTheReadersShownAndNoLonger holds
// what the owner's press on `read` gives: that page and none beneath
// it, for whom it named, for as long as the errand lives.
func TestCoworkErrandLets_APageIsReadForTheReadersShownAndNoLonger(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-lets")
	page, e, word := w.taken()
	cy, dee := w.member("cy"), w.member("dee")
	w.listed(page, w.ada, w.bob, cy)
	secret := w.child(w.page.ID, "Secret")
	below := w.child(secret, "Below")
	w.listed(secret, w.ada, w.bob)
	require.Empty(t, w.read(word, secret, below), "control: it reads neither by itself")

	require.NoError(t, w.asksToRead(word, page, secret))
	assert.Equal(t, []document.ErrandPage{{Page: secret, Readers: []string{cy}}}, w.asked(page).Pages)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}))
	run, word := w.again(page)
	require.False(t, run.Fresh)
	assert.Equal(t, map[string]bool{secret: true}, w.read(word, secret, below), "that page and none beneath it")
	require.NoError(t, w.progress(word, page), "it tells the readers the owner was shown")
	_, err := w.under(word, page, secret).Comment(ctx, document.CommentsOn{Org: w.w.org, Node: secret}, word.Bot,
		document.CommentDraft{Body: "noted"}, document.CommentTelling{Readers: map[string]bool{w.bob: true}})
	assert.ErrorIs(t, err, document.ErrErrandPage, "it is let to read the page and not to write there")

	// Somebody more reads the task, so the owner is asked again, and of
	// them alone.
	w.listed(page, w.ada, w.bob, cy, dee)
	require.ErrorIs(t, w.progress(word, page), document.ErrErrandReaders)
	assert.Equal(t, cowork.ErrandAsking, w.state(e.ID))
	again := w.asked(page)
	assert.Equal(t, document.ErrandAsksReaders, again.Kind)
	assert.Equal(t, []document.ErrandPage{{Page: secret, Readers: []string{dee}}}, again.Pages)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}))
	run, word = w.again(page)
	require.False(t, run.Fresh)
	require.NoError(t, w.progress(word, page), "control: they are let have it too")

	// The next errand of the same bot on the same task has none of it.
	require.NoError(t, w.store.ReleaseErrand(ctx, w.w.org, w.bob, page))
	require.NoError(t, w.assign(page, w.draft(page, w.scout)))
	run, word = w.again(page)
	assert.True(t, run.Fresh, "what the last errand read is told to nobody more")
	assert.Empty(t, w.read(word, secret))

	// What was let is kept after the page and all that was asked is gone.
	_, err = w.w.pool.Exec(ctx, `DELETE FROM cowork_nodes WHERE id = $1`, page)
	require.NoError(t, err)
	assert.Equal(t, []string{secret + " true " + cy, secret + " false " + dee}, w.letRecords(e.ID))
}

// letRecords are the errand's lets as its audit has them, given in the
// session they were answered in and not the run's.
func (w runWorld) letRecords(errand string) []string {
	w.t.Helper()
	rows, err := w.w.pool.Query(context.Background(),
		`SELECT let_page || ' ' || let_opens || ' ' || array_to_string(let_readers, ',') FROM cowork_errand_events
		 WHERE owner_grn = $1 AND errand_id = $2 AND let_page IS NOT NULL AND session_id = $3 ORDER BY id`, w.bob, errand, w.laptop)
	require.NoError(w.t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(w.t, err)
	return out
}

// TestCoworkErrandLets_OneErrandsIsNoOthers holds that a yes on one
// task says nothing on another, though the bot is the same.
func TestCoworkErrandLets_OneErrandsIsNoOthers(t *testing.T) {
	w := newRunWorld(t, "errand-lets-own")
	secret := w.child(w.page.ID, "Secret")
	w.listed(secret, w.bob)
	page, _, word := w.taken()
	require.NoError(t, w.asksToRead(word, page, secret))
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}))
	_, word = w.again(page)
	_, _, other := w.taken()
	assert.Empty(t, w.read(other, secret))
	assert.Equal(t, map[string]bool{secret: true}, w.read(word, secret), "control")
}

// TestCoworkErrandQuestion_StartingOverForgetsWhatWasRead holds the
// other answer to `readers`: nobody more is told anything.
func TestCoworkErrandQuestion_StartingOverForgetsWhatWasRead(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-start-over")
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	w.listed(under, w.ada, w.bob)
	require.ErrorIs(t, w.progress(word, page), document.ErrErrandReaders)
	assert.Equal(t, []document.ErrandPage{{Page: under, Readers: []string{document.ReadersOrg}}}, w.asked(page).Pages)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandStartOver}))
	w.opened(under)
	run, word := w.again(page)
	assert.True(t, run.Fresh, "though every reader of the task reads it all by now")
	assert.Equal(t, 2, run.Conversation)
	read, err := w.store.ErrandRead(ctx, w.w.org, page, word.Bot)
	require.NoError(t, err)
	assert.Empty(t, read)
	require.NoError(t, w.store.StopErrand(ctx, w.bob, word.ID, w.desk, run.Errand.Runs, document.ErrandCutOff))
	require.NoError(t, w.store.RestartErrand(ctx, w.bob, *w.task(page).Errand, run.Errand.Runs))
	run, _ = w.again(page)
	assert.False(t, run.Fresh, "it starts over once")
}

// TestCoworkErrandLets_WhatWasReadIsLetInItsConversationAlone holds
// that a yes to `readers` is no yes to reading the page again.
func TestCoworkErrandLets_WhatWasReadIsLetInItsConversationAlone(t *testing.T) {
	w := newRunWorld(t, "errand-lets-talk")
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	w.listed(under, w.bob)
	require.ErrorIs(t, w.progress(word, page), document.ErrErrandReaders)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}))
	_, word = w.again(page)
	require.NoError(t, w.progress(word, page))
	assert.Empty(t, w.read(word, under), "the page is not opened by it")
}

// TestCoworkErrandQuestion_OfAPageThatIsNotThereNamesNobody holds that
// the bot is told the same and that no press opens it.
func TestCoworkErrandQuestion_OfAPageThatIsNotThereNamesNobody(t *testing.T) {
	w := newRunWorld(t, "errand-asks-none")
	for _, about := range []string{"no page", "7f9c24e8-3b12-4f0a-9d6e-5a1b2c3d4e5f"} {
		page, e, word := w.taken()
		require.NoError(t, w.asksToRead(word, page, about))
		assert.Equal(t, []document.ErrandPage{{Page: about}}, w.asked(page).Pages)
		assert.ErrorIs(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}), document.ErrErrandAnswer)
		assert.Equal(t, cowork.ErrandAsking, w.state(e.ID))
		require.NoError(t, w.answer(page, document.ErrandAnswer{Words: "there is none"}), "control: it is answered in words")
	}
}

// TestCoworkErrandQuestion_IsHeldToWhatWasRead holds that a question is
// a write: what it would tell the task's readers is asked of its owner
// first.
func TestCoworkErrandQuestion_IsHeldToWhatWasRead(t *testing.T) {
	w := newRunWorld(t, "errand-asks-held")
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	w.listed(under, w.ada, w.bob)
	err := w.asks(word, page, document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{Text: "Is it 40?"}})
	require.ErrorIs(t, err, document.ErrErrandReaders)
	got := w.asked(page)
	assert.Equal(t, document.ErrandAsksReaders, got.Kind)
	assert.Empty(t, got.Asks.Text)
}

// TestCoworkErrandQuestion_OneOfTwoAnswersIsKept has the owner answer
// the same question twice at once.
func TestCoworkErrandQuestion_OneOfTwoAnswersIsKept(t *testing.T) {
	w := newRunWorld(t, "errand-answers-race")
	for i := range 5 {
		page, e, word := w.taken()
		require.NoError(t, w.asks(word, page, document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{Text: "Which?"}}))
		held, id := *w.task(page).Errand, w.asked(page).ID
		out := make(chan error, 2)
		for n := range 2 {
			go func() {
				out <- w.store.AnswerOwner(context.Background(), held, id, w.laptop, document.ErrandAnswer{Words: strconv.Itoa(n)})
			}()
		}
		first, second := <-out, <-out
		if first != nil {
			first, second = second, first
		}
		require.NoError(t, first, "round %d", i)
		require.ErrorIs(t, second, document.ErrAnswered, "round %d", i)
		assert.Equal(t, cowork.ErrandWaiting, w.state(e.ID))
	}
}

// TestCoworkErrandQuestion_AnAnswerBringsBackNothingThatEnds has the
// owner answer while the errand ends in each way a person ends it. The
// errand is over whichever comes first, and what was let goes with it.
func TestCoworkErrandQuestion_AnAnswerBringsBackNothingThatEnds(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-answer-ends")
	secret := w.child(w.page.ID, "Secret")
	move := func(page string, step document.TaskStep) error {
		step.Over = w.task(page).Last.ID
		return w.store.MoveTask(ctx, w.w.org, w.bob, page, step)
	}
	for name, end := range map[string]func(page string) error{
		"taken back":        func(page string) error { return w.store.ReleaseErrand(ctx, w.w.org, w.bob, page) },
		"done":              func(page string) error { return move(page, document.TaskStep{Move: cowork.MoveFinish}) },
		"given to somebody": func(page string) error { return move(page, document.TaskStep{Move: cowork.MoveAssign, To: w.ada}) },
	} {
		for i := range 4 {
			round := fmt.Sprintf("%s, round %d", name, i)
			page, e, word := w.taken()
			require.NoError(t, w.asksToRead(word, page, secret))
			held, id := *w.task(page).Errand, w.asked(page).ID
			answered := make(chan error, 1)
			go func() {
				answered <- w.store.AnswerOwner(ctx, held, id, w.laptop, document.ErrandAnswer{Press: document.ErrandLet})
			}()
			require.NoError(t, end(page), round)
			if err := <-answered; err != nil {
				assert.ErrorIs(t, err, document.ErrErrandOver, round)
			}
			assert.Equal(t, cowork.ErrandOver, w.state(e.ID), round)
			assert.Error(t, w.hear(word), round)
			_, err := w.take(e, w.desk, runKey("c"))
			assert.Error(t, err, "%s: no run begins", round)
		}
	}
}

// TestCoworkErrandQuestion_ReadersTooManyToNameAreLetByNobody holds
// that an owner lets nobody have a page whom they were not shown.
func TestCoworkErrandQuestion_ReadersTooManyToNameAreLetByNobody(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-many")
	secret := w.child(w.page.ID, "Secret")
	many := &document.ErrandAsked{Lets: map[string]bool{secret: false}}

	page, _, word := w.taken()
	ask := document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I?"}, Pages: []document.ErrandPage{{Page: secret}}}
	require.NoError(t, w.under(word, page, page).AskOwner(ctx, w.w.org, ask, many))
	got := w.asked(page)
	assert.True(t, got.Many)
	assert.Equal(t, []document.ErrandPage{{Page: secret}}, got.Pages)
	assert.ErrorIs(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}), document.ErrErrandAnswer)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Words: "no"}))

	// The same of what it had read, where the organization came to have
	// more than are asked about.
	page, _, word = w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	write := w.store.Under(document.ErrandWrite{Word: word, Target: page, Asked: document.ErrandAsked{Lets: map[string]bool{under: false}}})
	err := write.MoveTask(ctx, w.w.org, w.bob, page, document.TaskStep{Move: cowork.MoveProgress, Over: w.task(page).Last.ID, Note: "half"})
	require.ErrorIs(t, err, document.ErrErrandReaders)
	assert.True(t, w.asked(page).Many)
	assert.ErrorIs(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}), document.ErrErrandAnswer)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandStartOver}))
	run, _ := w.again(page)
	assert.True(t, run.Fresh)
}

// TestCoworkErrandQuestion_AnUnsettledPageIsAskedForAllTheSame holds
// that a bot is not told that the policy service lags behind a page,
// which would say that its owner reads it.
func TestCoworkErrandQuestion_AnUnsettledPageIsAskedForAllTheSame(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-unsettled")
	secret := w.child(w.page.ID, "Secret")
	page, _, word := w.taken()
	ask := document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I?"}, Pages: []document.ErrandPage{{Page: secret}}}
	require.NoError(t, w.under(word, page, page).AskOwner(ctx, w.w.org, ask, &document.ErrandAsked{Lets: map[string]bool{secret: true}, Stamp: "of before"}))
	assert.True(t, w.asked(page).Many)
}

// TestCoworkErrandLets_WhatIsGoneIsLetToNobody holds that a page the
// bot had read has to be there for the owner to let more have it.
func TestCoworkErrandLets_WhatIsGoneIsLetToNobody(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-gone")
	page, _, word := w.taken()
	under := w.child(page, "Notes")
	w.read(word, under)
	w.listed(under, w.ada, w.bob)
	require.ErrorIs(t, w.progress(word, page), document.ErrErrandReaders)
	_, err := w.w.pool.Exec(ctx, `DELETE FROM cowork_nodes WHERE id = $1`, under)
	require.NoError(t, err)
	assert.ErrorIs(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}), document.ErrUnknownNode)
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandStartOver}))
}

// TestCoworkErrandQuestion_ATaskIsToldOfItsOwnErrandsQuestionAlone has a
// list read a task's errand, and another errand ask on that page before
// the list reads what is asked.
func TestCoworkErrandQuestion_ATaskIsToldOfItsOwnErrandsQuestionAlone(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-other-question")
	page, _, _ := w.taken()
	read := w.task(page)
	require.NoError(t, w.store.ReleaseErrand(ctx, w.w.org, w.bob, page))
	require.NoError(t, w.assign(page, w.draft(page, w.scout)))
	_, word := w.again(page)
	require.NoError(t, w.asks(word, page, document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{Text: "Which?"}}))
	require.NoError(t, w.store.ReadErrandQuestions(ctx, w.w.org, []document.TaskPage{read}))
	assert.Nil(t, read.Errand.Question)
	assert.Equal(t, "Which?", w.asked(page).Asks.Text, "control")
}

// TestCoworkErrandQuestion_ReadersNobodyCountedAreLetByNobody has the
// owner come to read the page after the bot asked for it. Nobody counted
// who else would read it, so the question goes on taking no yes.
func TestCoworkErrandQuestion_ReadersNobodyCountedAreLetByNobody(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-uncounted")
	secret := w.child(w.page.ID, "Secret")
	ask := document.ErrandQuestion{Kind: document.ErrandAsksRead, Asks: cowork.Question{Text: "May I?"}, Pages: []document.ErrandPage{{Page: secret}}}
	for name, readers := range map[string]*document.ErrandAsked{"not the owner's to read": nil, "in the trash": {Lets: map[string]bool{secret: true}}} {
		page, _, word := w.taken()
		if readers != nil {
			execSQL(t, w.w.pool, `UPDATE cowork_nodes SET trashed_at = now() WHERE id = $1`, secret)
		}
		require.NoError(t, w.under(word, page, page).AskOwner(ctx, w.w.org, ask, readers), name)
		execSQL(t, w.w.pool, `UPDATE cowork_nodes SET trashed_at = NULL WHERE id = $1`, secret)
		assert.True(t, w.asked(page).Many, name)
		assert.ErrorIs(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}), document.ErrErrandAnswer, name)
		require.NoError(t, w.answer(page, document.ErrandAnswer{Words: "ask again"}), name)
	}
}
