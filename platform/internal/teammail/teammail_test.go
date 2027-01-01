package teammail_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	kim = "grn:root/iam/user/kim"
	lee = "grn:root/iam/user/lee"
	ops = "grn:acme/iam/group/ops"
	web = "grn:acme/iam/group/web"
	top = "grn:acme/iam/group/top"
)

var acme = grn.Org("acme")

func person(who string) teammail.Party { return teammail.Party{GRN: who, Owner: who} }

func bot(id string) teammail.Party {
	return teammail.Party{GRN: "grn:acme/iam/bot/" + id, Owner: acme.String()}
}

// fixed is a store whose teams change after each write that begins, by
// charts, and which keeps the pieces that wait.
type fixed struct {
	teammail.Store
	charts  []teammail.Chart
	pieces  []teammail.Piece
	read    int
	bodies  int
	stored  []teammail.Receiver
	pending int
	// gone is a piece that is deleted once it is found.
	gone string
}

func (f *fixed) next() teammail.Chart {
	c := f.charts[min(f.pending, len(f.charts)-1)]
	f.pending++
	return c
}

func (f *fixed) Chart(context.Context, grn.GRN) (teammail.Chart, error) { return f.next(), nil }

func (f *fixed) Send(_ context.Context, _ grn.GRN, d teammail.Draft, settle teammail.Settle) (teammail.Piece, error) {
	r, err := settle(f.next())
	if err != nil {
		return teammail.Piece{}, err
	}
	f.stored = append(f.stored, r)
	return teammail.Piece{ID: "1", Team: d.Team}, nil
}

func (f *fixed) Waiting(_ context.Context, _ grn.GRN, _ teammail.Selection, filter listfilter.Filter) ([]teammail.Piece, error) {
	var out []teammail.Piece
	for _, p := range f.pieces {
		if filter.After.IsZero() || p.ID > filter.After.ID {
			out = append(out, p)
		}
	}
	out = out[:min(len(out), filter.Limit)]
	f.read += len(out)
	return out, nil
}

func (f *fixed) Bodies(_ context.Context, _ grn.GRN, ids []string) (map[string]teammail.Said, error) {
	f.bodies += len(ids)
	out := map[string]teammail.Said{}
	for _, id := range ids {
		if id != f.gone {
			out[id] = teammail.Said{Body: "body " + id, Outside: true}
		}
	}
	return out, nil
}

// line has ops under web under top, with the contacts given.
func line(contacts map[string]teammail.Party) teammail.Chart {
	return teammail.Chart{Admins: []string{lee}, Teams: map[string]teammail.Place{
		ops: {Name: "Ops", Parent: web, Contact: contacts[ops]},
		web: {Name: "Web", Parent: top, Contact: contacts[web]},
		top: {Name: "Top", Contact: contacts[top]},
	}}
}

// TestDeliver_AsksOnceForTheWholeWay holds that every bot on the way up
// is asked about in one round, and that who receives is the nearest who
// may.
func TestDeliver_AsksOnceForTheWholeWay(t *testing.T) {
	f := &fixed{charts: []teammail.Chart{line(map[string]teammail.Party{ops: bot("a"), web: bot("b"), top: bot("c")})}}
	var rounds [][]teammail.Pair
	ask := func(_ context.Context, pairs []teammail.Pair) ([]bool, error) {
		rounds = append(rounds, pairs)
		out := make([]bool, len(pairs))
		for i, p := range pairs {
			out[i] = p.Bot != bot("a")
		}
		return out, nil
	}
	_, way, err := teammail.NewService(f).Deliver(context.Background(), acme, teammail.Draft{Team: ops, Writer: person(kim)}, ask)
	require.NoError(t, err)
	require.Len(t, rounds, 1)
	assert.Len(t, rounds[0], 3)
	assert.Equal(t, []teammail.Named{{ID: ops, Name: "Ops"}, {ID: web, Name: "Web"}}, way)
	assert.Equal(t, []teammail.Receiver{{Received: teammail.ByAbove, Team: web, Contact: bot("b").GRN}}, f.stored)
}

// TestDeliver_BeginsAgainWhereWhoReceivesChanged has another contact by
// the time of the write: it is asked about before anything is stored.
func TestDeliver_BeginsAgainWhereWhoReceivesChanged(t *testing.T) {
	f := &fixed{charts: []teammail.Chart{
		line(map[string]teammail.Party{ops: bot("a")}), line(map[string]teammail.Party{ops: bot("b")}),
	}}
	asked := []string{}
	ask := func(_ context.Context, pairs []teammail.Pair) ([]bool, error) {
		for _, p := range pairs {
			asked = append(asked, p.Bot.GRN)
		}
		return []bool{true}, nil
	}
	_, _, err := teammail.NewService(f).Deliver(context.Background(), acme, teammail.Draft{Team: ops, Writer: person(kim)}, ask)
	require.NoError(t, err)
	assert.Equal(t, []string{bot("a").GRN, bot("b").GRN}, asked)
	require.Len(t, f.stored, 1)
	assert.Equal(t, bot("b").GRN, f.stored[0].Contact)

	// One that never settles is no answer, and nothing is stored.
	f = &fixed{}
	for i := range 20 {
		f.charts = append(f.charts, line(map[string]teammail.Party{ops: bot(fmt.Sprint(i))}))
	}
	_, _, err = teammail.NewService(f).Deliver(context.Background(), acme, teammail.Draft{Team: ops, Writer: person(kim)}, ask)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	assert.Empty(t, f.stored)

	// Where nothing was decided nothing is stored, and nobody passed over.
	down := errors.New("down")
	f = &fixed{charts: []teammail.Chart{line(map[string]teammail.Party{ops: bot("a")})}}
	_, _, err = teammail.NewService(f).Deliver(context.Background(), acme, teammail.Draft{Team: ops, Writer: person(kim)},
		func(context.Context, []teammail.Pair) ([]bool, error) { return nil, down })
	assert.ErrorIs(t, err, down)
	assert.Empty(t, f.stored)
}

// TestReceived_StopsLookingAndSaysWhere has a reader for whom most of
// what waits is not: a read looks through so many and goes on from
// there, and every piece of theirs is met once.
func TestReceived_StopsLookingAndSaysWhere(t *testing.T) {
	const waiting = 2*teammail.MaxScanned + 150
	f := &fixed{charts: []teammail.Chart{line(map[string]teammail.Party{ops: person(kim)})}}
	want := []string{}
	for i := range waiting {
		p := teammail.Piece{ID: fmt.Sprintf("%05d", i), Team: web, Writer: bot("a"), Received: teammail.ByAdmins, CreatedAt: time.Unix(int64(i), 0)}
		if i%700 == 10 {
			p.Team, p.Received = ops, teammail.ByTeam
			want = append(want, p.ID)
		}
		f.pieces = append(f.pieces, p)
	}
	s := teammail.NewService(f)
	got, at, rounds := []string{}, listfilter.Cursor{}, 0
	for {
		f.read = 0
		w, err := s.Received(context.Background(), acme, kim, 10, at, nil)
		require.NoError(t, err)
		assert.LessOrEqual(t, f.read, teammail.MaxScanned)
		rounds++
		for _, p := range w.Pieces {
			assert.Equal(t, "body "+p.ID, p.Body)
			got = append(got, p.ID)
		}
		if at = w.At; !w.More {
			break
		}
	}
	assert.Equal(t, want, got)
	assert.Equal(t, 3, rounds)
	assert.Equal(t, len(want), f.bodies, "no body is read of what is passed over")

	f.gone = want[0]
	w, err := s.Received(context.Background(), acme, kim, 10, listfilter.Cursor{}, nil)
	require.NoError(t, err)
	for _, p := range w.Pieces {
		assert.NotEqual(t, f.gone, p.ID, "one that went as it was read")
	}

	w, err = s.Received(context.Background(), acme, kim, 1, listfilter.Cursor{}, nil)
	require.NoError(t, err)
	assert.True(t, w.More, "a full page with another piece past it")
	w, err = s.Received(context.Background(), acme, kim, 1, w.At, nil)
	require.NoError(t, err)
	require.Len(t, w.Pieces, 1)
	assert.Equal(t, want[1], w.Pieces[0].ID)
}
