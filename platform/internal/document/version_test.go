package document_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

const (
	pAda = "grn:garam:iam::user/ada"
	pBob = "grn:garam:iam::user/bob"
	pEve = "grn:garam:iam::user/eve"
)

// history changes a page's fields one change at a time and keeps each
// as the store does, newest first.
type history struct {
	t       *testing.T
	now     document.Fields
	changes []document.Change
}

func (h *history) change(by string, set func(*document.Fields)) {
	h.t.Helper()
	next := h.now
	next.Properties = document.Properties{}
	for k, v := range h.now.Properties {
		next.Properties[k] = v
	}
	set(&next)
	was, err := document.WasOf(h.now, next)
	require.NoError(h.t, err)
	raw, err := json.Marshal(was)
	require.NoError(h.t, err)
	var kept document.Was
	require.NoError(h.t, json.Unmarshal(raw, &kept), "as the row holds it")
	h.changes = append([]document.Change{{By: by, Was: kept}}, h.changes...)
	h.now = next
}

func (h *history) takeBack(who string) (document.Fields, []string) {
	h.t.Helper()
	out, kept, err := document.TakeBackFields(h.now, h.changes, who, nil)
	require.NoError(h.t, err)
	return out, kept
}

func status(s string) func(*document.Fields) {
	return func(f *document.Fields) { f.Properties["status"] = json.RawMessage(`"` + s + `"`) }
}

// TestTakeBackFields_WhatAPageIs takes changes back on a page that was
// made a drawer, or a page again, in each way there is.
func TestTakeBackFields_WhatAPageIs(t *testing.T) {
	unmarked := false
	marked, plain, views := cowork.NewFolder(), cowork.NewSheet(), cowork.NewSheet()
	plain.Drawer = &unmarked
	field := cowork.NewSheet()
	field.Properties = []cowork.Definition{{ID: "pfee", Name: "Fee", Kind: cowork.KindText}}
	fieldMarked, fieldUnmarked := field, field
	fieldMarked.Drawer, fieldUnmarked.Drawer = marked.Drawer, &unmarked
	fielded := marked
	fielded.Properties = field.Properties
	sheet := func(s *cowork.Sheet, own bool) func(*document.Fields) {
		return func(f *document.Fields) { f.Sheet, f.OwnSheet = s, own }
	}
	type step struct {
		by  string
		set func(*document.Fields)
	}
	for _, tc := range []struct {
		name           string
		sheet          *cowork.Sheet
		own            bool
		steps          []step
		drawer, mark   bool
		keepsTheDrawer bool
	}{
		{name: "a mark taken back over a to-do stays off",
			sheet: &marked, steps: []step{{pBob, sheet(&plain, true)}, {pAda, status("doing")}},
			keepsTheDrawer: true},
		{name: "a drawer write taken back over a to-do leaves a page",
			sheet: &views, steps: []step{{pBob, sheet(&views, true)}, {pAda, status("doing")}},
			keepsTheDrawer: true},
		{name: "a field added to a page without a sheet leaves a page",
			steps: []step{{pAda, status("doing")}, {pBob, sheet(&field, false)}}},
		{name: "a field added to a page with views of its own leaves a page",
			sheet: &views, own: true, steps: []step{{pBob, sheet(&field, false)}}},
		{name: "a drawer write alone goes back",
			sheet: &views, own: true, steps: []step{{pBob, sheet(&views, false)}}},
		{name: "another marked it after",
			sheet: &views, own: true,
			steps:  []step{{pBob, sheet(&marked, false)}, {pBob, sheet(&plain, true)}, {pAda, sheet(&marked, false)}},
			drawer: true, mark: true, keepsTheDrawer: true},
		{name: "another unmarked it after",
			sheet: &views, own: true,
			steps:          []step{{pBob, sheet(&marked, false)}, {pAda, sheet(&plain, true)}},
			keepsTheDrawer: true},
		{name: "a mark taken off a drawer leaves the drawer",
			sheet: &views, steps: []step{{pBob, sheet(&marked, false)}},
			drawer: true},
		{name: "a drawer with fields emptied and unmarked over a to-do stays a page",
			sheet: &fielded, steps: []step{{pBob, sheet(&plain, true)}, {pAda, status("doing")}},
			keepsTheDrawer: true},
		{name: "another marked and unmarked a page a field made a drawer",
			sheet: &views, own: true,
			steps:  []step{{pBob, sheet(&field, false)}, {pAda, sheet(&fieldMarked, false)}, {pAda, sheet(&fieldUnmarked, false)}},
			drawer: true, keepsTheDrawer: true},
		{name: "a drawer unmarked is one again",
			sheet: &marked, steps: []step{{pBob, sheet(&plain, true)}},
			drawer: true, mark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &history{t: t, now: document.Fields{Properties: document.Properties{}, Sheet: tc.sheet, OwnSheet: tc.own}}
			for _, s := range tc.steps {
				h.change(s.by, s.set)
			}

			out, kept := h.takeBack(pBob)

			assert.Equal(t, tc.drawer, out.Sheet != nil && !out.OwnSheet, "drawer")
			assert.Equal(t, tc.mark, out.Sheet != nil && out.Sheet.Marked(), "mark")
			assert.Equal(t, tc.keepsTheDrawer, slices.Contains(kept, "sheet:drawer"), "kept %v", kept)
		})
	}
}

// TestTakeBackFields_NeverMakesAToDoADrawer takes each principal's
// changes back after every short run of changes by two people, and holds
// that no page that was a to-do comes out a drawer (ADR-0410).
func TestTakeBackFields_NeverMakesAToDoADrawer(t *testing.T) {
	fee := []cowork.Definition{{ID: "pfee", Name: "Fee", Kind: cowork.KindText}}
	on := true
	// write changes the sheet as a sheet write does.
	write := func(set func(*cowork.Sheet)) func(*document.Fields) {
		return func(f *document.Fields) {
			next := cowork.NewSheet()
			if f.Sheet != nil {
				next = *f.Sheet
			}
			set(&next)
			f.OwnSheet = cowork.MadeForOwn(f.OwnSheet, f.Sheet, next)
			f.Sheet = &next
		}
	}
	ops := []func(*document.Fields){
		write(func(s *cowork.Sheet) { s.Drawer = &on }),
		write(func(s *cowork.Sheet) { s.Drawer = nil }),
		write(func(s *cowork.Sheet) { s.Properties = fee }),
		write(func(s *cowork.Sheet) { s.Properties = []cowork.Definition{} }),
		write(func(s *cowork.Sheet) { s.Views = s.Views[:1] }),
		write(func(s *cowork.Sheet) { s.Template = "Agenda" }),
		write(func(s *cowork.Sheet) { s.Template = "" }),
		write(func(s *cowork.Sheet) { s.Drawer, s.Properties, s.Template = nil, []cowork.Definition{}, "" }),
		status("doing"),
		func(f *document.Fields) { delete(f.Properties, "status") },
	}
	drawer := func(f document.Fields) bool { return f.Sheet != nil && !f.OwnSheet }
	todo := func(f document.Fields) bool { return f.Properties["status"] != nil }

	views, marked := cowork.NewSheet(), cowork.NewFolder()
	fielded := cowork.NewFolder()
	fielded.Properties = fee
	starts := []document.Fields{{}, {Sheet: &views, OwnSheet: true}, {Sheet: &marked}, {Sheet: &fielded}}

	var walk func(h history, left int)
	walk = func(h history, left int) {
		for _, who := range []string{pAda, pBob} {
			out, _ := h.takeBack(who)
			if !drawer(h.now) && (todo(h.now) || todo(out)) {
				require.Falsef(t, drawer(out), "taking back %s: now %+v, out %+v, changes %+v", who, h.now, out, h.changes)
			}
		}
		if left == 0 {
			return
		}
		for _, who := range []string{pAda, pBob} {
			for _, op := range ops {
				next := h
				next.changes = slices.Clone(h.changes)
				next.change(who, op)
				// No history holds a to-do that is a drawer.
				if !(drawer(next.now) && todo(next.now)) {
					walk(next, left-1)
				}
			}
		}
	}
	for _, start := range starts {
		start.Properties = document.Properties{}
		walk(history{t: t, now: start}, 3)
	}
}

// A change kept before what the sheet made of its page was recorded was
// a drawer's.
func TestFieldsBefore_ASheetKeptWithoutItsKindWasADrawers(t *testing.T) {
	views := cowork.NewSheet()
	raw, err := json.Marshal(views)
	require.NoError(t, err)

	before, err := document.Fields{Sheet: &views, OwnSheet: true}.Before(document.Was{Sheet: raw})

	require.NoError(t, err)
	assert.False(t, before.OwnSheet)
}

func TestFieldsBefore_WalksEveryChangeBack(t *testing.T) {
	h := &history{t: t, now: document.Fields{Title: "A", Properties: document.Properties{}}}
	states := []document.Fields{h.now}
	sheet := cowork.NewSheet()
	for _, set := range []func(*document.Fields){
		func(f *document.Fields) { f.Title = "B" }, status("doing"), status("done"),
		func(f *document.Fields) { f.Sheet = &sheet }, func(f *document.Fields) { delete(f.Properties, "status"); f.Title = "" },
		func(f *document.Fields) { f.Sheet = nil },
	} {
		h.change(pAda, set)
		states = append(states, h.now)
	}
	now := h.now
	for i, c := range h.changes {
		var err error
		now, err = now.Before(c.Was)
		require.NoError(t, err)
		assert.Equal(t, states[len(states)-2-i], now)
	}
}

func TestTakeBackFields_PutsBackWhatThePrincipalChangedLastAndNamesTheRest(t *testing.T) {
	h := &history{t: t, now: document.Fields{Title: "Plan", Properties: document.Properties{"status": json.RawMessage(`"planned"`)}}}
	h.change(pBob, func(f *document.Fields) { f.Title = "Bob's plan" })
	h.change(pBob, status("doing"))
	h.change(pBob, status("waiting"))
	h.change(pBob, func(f *document.Fields) { f.Properties["assignee"] = json.RawMessage(`"` + pBob + `"`) })
	h.change(pAda, func(f *document.Fields) { f.Title = "Ada's plan" })

	out, kept := h.takeBack(pBob)
	assert.Equal(t, "Ada's plan", out.Title, "someone else changed it after")
	assert.Equal(t, []string{"title"}, kept)
	assert.JSONEq(t, `"planned"`, string(out.Properties["status"]), "what it held before Bob's first change")
	assert.NotContains(t, out.Properties, "assignee")

	out, kept = h.takeBack(pAda)
	assert.Equal(t, "Bob's plan", out.Title)
	assert.Empty(t, kept)
	out, kept = h.takeBack("grn:garam:iam::user/cy")
	assert.Equal(t, h.now, out)
	assert.Empty(t, kept)
}

func TestTakeBackFields_AValueItsPropertyNoLongerReadsStays(t *testing.T) {
	h := &history{t: t, now: document.Fields{Properties: document.Properties{"p-gone": json.RawMessage(`"old"`)}}}
	h.change(pBob, func(f *document.Fields) { delete(f.Properties, "p-gone") })
	out, kept := h.takeBack(pBob)
	assert.NotContains(t, out.Properties, "p-gone")
	assert.Equal(t, []string{"property:p-gone"}, kept)
}

func TestTakeBackFields_TakesASheetBackEntryByEntry(t *testing.T) {
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "a", Name: "A", Kind: cowork.KindText}}
	with := func(edit func(*cowork.Sheet)) func(*document.Fields) {
		return func(f *document.Fields) {
			next := *f.Sheet
			next.Properties = slices.Clone(next.Properties)
			next.Views = slices.Clone(next.Views)
			edit(&next)
			f.Sheet = &next
		}
	}
	h := &history{t: t, now: document.Fields{Properties: document.Properties{}, Sheet: &sheet}}
	h.change(pBob, with(func(s *cowork.Sheet) {
		s.Properties = append(s.Properties, cowork.Definition{ID: "b", Name: "B", Kind: cowork.KindNumber})
	}))
	h.change(pAda, with(func(s *cowork.Sheet) {
		s.Properties = append(s.Properties, cowork.Definition{ID: "c", Name: "C", Kind: cowork.KindText})
	}))
	h.change(pBob, with(func(s *cowork.Sheet) { s.Properties[0].Name = "Bob's A" }))
	h.change(pBob, with(func(s *cowork.Sheet) { s.Template = "hello" }))

	out, kept := h.takeBack(pBob)
	assert.Empty(t, kept)
	names := []string{}
	for _, d := range out.Sheet.Properties {
		names = append(names, d.Name)
	}
	assert.Equal(t, []string{"A", "C"}, names, "Ada's entry stands")
	assert.Empty(t, out.Sheet.Template)
}

func TestTakeBackBody_UndoesOnePrincipalsUpdatesAndKeepsWhatAnEditorHoldsUnsent(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo\nthree")
	base := s.state.State
	adaEd, bobEd := s.join(), s.join()
	var updates [][]byte
	var mine []bool
	push := func(u []byte, isBob bool) {
		require.NoError(t, s.push(u))
		updates, mine = append(updates, u), append(mine, isBob)
	}
	push(bobEd.edit(document.Op{Insert: "BOB "}), true)
	push(adaEd.edit(document.Op{Retain: 13}, document.Op{Insert: " ADA"}), false)
	push(bobEd.edit(document.Op{Retain: 8}, document.Op{Delete: 3}, document.Op{Insert: "2"}), true)
	adaEd.receive(updates[0])
	unsent := adaEd.edit(document.Op{Insert: "typing "})

	undo, err := s.e.TakeBack(base, updates, mine)
	require.NoError(t, err)
	update, body, err := document.TakeBackBody(s.e, document.NodePage, undo, s.state)
	require.NoError(t, err)
	assert.Equal(t, "one\ntwo\nthree ADA", body)
	s.keep(update, body)
	require.NoError(t, s.push(unsent))
	assert.Equal(t, "typing one\ntwo\nthree ADA", s.body)
	adaEd.catchUp(s)
	assert.Equal(t, s.body, adaEd.text())

	undo, err = s.e.TakeBack(base, updates, []bool{false, false, false})
	require.NoError(t, err)
	none, _, err := document.TakeBackBody(s.e, document.NodePage, undo, s.state)
	require.NoError(t, err)
	assert.Nil(t, none)
}

func TestRevertAndTakeBack_RefuseWhatNamesNoPast(t *testing.T) {
	_, err := document.Revert{}.Check()
	assert.ErrorIs(t, err, document.ErrRevert)
	_, err = document.Revert{Version: 1, At: time.Now()}.Check()
	assert.ErrorIs(t, err, document.ErrRevert)
	_, err = document.Revert{Version: 1, Note: strings.Repeat("x", 201)}.Check()
	assert.ErrorIs(t, err, document.ErrNote)
	_, err = document.TakeBack{Principal: "bob", Since: 1}.Check()
	assert.ErrorIs(t, err, document.ErrPrincipal)
	_, err = document.TakeBack{Principal: pAda}.Check()
	assert.ErrorIs(t, err, document.ErrVersion)
	_, err = document.VersionName("a\nb")
	assert.ErrorIs(t, err, document.ErrVersionName)
	_, err = document.VersionName(strings.Repeat("x", 101))
	assert.ErrorIs(t, err, document.ErrVersionName)
}

func TestTells_WhomAChangeCallsOnAndWhoAnswersForAReview(t *testing.T) {
	before := page("n", map[string]any{"assignee": pAda, "status": "doing"})
	before.Editor = pAda
	after := page("n", map[string]any{"assignee": pAda, "status": "review"})
	after.Editor = pBob
	review := func(whom ...string) []document.Telling {
		return []document.Telling{{Kind: document.NoticeReview, Whom: append([]string{}, whom...), Owner: true}}
	}
	assert.Equal(t, review(), document.Tells(&before, after), "nobody it waits on and nobody who answers for it")
	assert.Empty(t, document.Tells(&after, after), "an item in review already tells nobody again")

	after = page("n", map[string]any{"assignee": pAda, "accountable": pBob, "status": "review"})
	after.Editor = pAda
	assert.Equal(t, review(pBob), document.Tells(&before, after), "who answers for it")
	after.Editor = pBob
	assert.Equal(t, review(), document.Tells(&before, after), "not who did it")

	after = before
	after.Body = "for [@Bob](person:" + pBob + ") and [@me](person:" + pAda + ")"
	assert.Equal(t, []document.Telling{{Kind: document.NoticeMentioned, Whom: []string{pBob}}}, document.Tells(&before, after))

	asked := page("n", map[string]any{"assignee": pAda, "status": "review", "next": pBob, "requested_by": pBob})
	asked.Editor = pAda
	assert.Equal(t, review(pBob), document.Tells(&before, asked), "whoever a review waits on")
	other := page("n", map[string]any{"assignee": pAda, "status": "review", "next": pEve, "requested_by": pBob})
	other.Editor = pAda
	assert.Equal(t, []document.Telling{{Kind: document.NoticeReview, Whom: []string{pEve}}}, document.Tells(&asked, other),
		"it waits on somebody else now")
	done := page("n", map[string]any{"assignee": pAda, "status": "done", "requested_by": pBob, "accountable": pEve})
	done.Editor = pAda
	assert.Equal(t, []document.Telling{{Kind: document.NoticeDone, Whom: []string{pBob, pEve}}}, document.Tells(&before, done))
	assert.Empty(t, document.Tells(&done, done))

	named := page("n", map[string]any{"assignee": pBob, "attendees": []string{pBob, pEve}})
	named.Editor = pAda
	assert.Equal(t, []document.Telling{{Kind: document.NoticeAssigned, Whom: []string{pBob, pEve}}}, document.Tells(nil, named),
		"a new page tells whom it names, each once")
}
