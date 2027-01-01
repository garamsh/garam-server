package teammail

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// Service sends a team's mail and answers it to whoever receives it.
type Service struct{ Store }

// NewService constructs a Service over store.
func NewService(store Store) *Service { return &Service{store} }

// unasked is a decision that waits for pairs nobody was asked about.
type unasked struct{ pairs []Pair }

func (unasked) Error() string { return "not asked yet" }

// learn asks about pairs and keeps the answers.
func (v verdicts) learn(ctx context.Context, ask Ask, pairs []Pair) error {
	var asked []Pair
	seen := map[Pair]bool{}
	for _, p := range pairs {
		if !seen[p] {
			seen[p] = true
			asked = append(asked, p)
		}
	}
	answers, err := ask(ctx, asked)
	if err != nil {
		return err
	}
	for i, p := range asked {
		v[p] = answers[i]
	}
	return nil
}

// settled runs write until nothing it decides by is left to ask. The
// policy service is asked with no transaction open, so where who
// receives is not who was asked about, write wrote nothing and runs
// again.
func (v verdicts) settled(ctx context.Context, ask Ask, write func() error) error {
	for range attempts {
		err := write()
		var waits unasked
		if !errors.As(err, &waits) {
			return err
		}
		if err := v.learn(ctx, ask, waits.pairs); err != nil {
			return err
		}
	}
	return errUnsettled
}

// Named is a team by address and name.
type Named struct{ ID, Name string }

// way is the teams from one up to another above it, both included, and
// none where to is empty.
func (c Chart) way(from, to string) []Named {
	if to == "" {
		return nil
	}
	var out []Named
	for at := from; at != ""; at = c.Teams[at].Parent {
		out = append(out, Named{ID: at, Name: c.Teams[at].Name})
		if at == to {
			break
		}
	}
	return out
}

// Deliver stores d for whoever receives it, and answers it with the way
// up to the team whose contact that is, empty for the owners and
// administrators.
func (s *Service) Deliver(ctx context.Context, org grn.GRN, d Draft, ask Ask) (Piece, []Named, error) {
	v := verdicts{}
	var stored Piece
	var to []Named
	err := v.settled(ctx, ask, func() error {
		var err error
		stored, err = s.Send(ctx, org, d, func(c Chart) (Receiver, error) {
			if _, ok := c.Teams[d.Team]; !ok {
				return Receiver{}, ErrTeamNotFound
			}
			r, pairs := c.first(d.Team, d.Writer, v)
			if len(pairs) > 0 {
				return Receiver{}, unasked{pairs}
			}
			if r.Contact == "" && len(r.People) == 0 {
				return Receiver{}, ErrSelf
			}
			to = c.way(d.Team, r.Team)
			return r, nil
		})
		return err
	})
	return stored, to, err
}

// Receives answers, of each of teams, the way up to the team whose
// contact would receive what writer sent it now, leaving out one whose
// mail the owners and administrators would.
func (s *Service) Receives(ctx context.Context, org grn.GRN, writer Party, teams []string, ask Ask) (map[string][]Named, error) {
	c, err := s.Chart(ctx, org)
	if err != nil {
		return nil, err
	}
	v, out := verdicts{}, map[string][]Named{}
	err = v.settled(ctx, ask, func() error {
		var pairs []Pair
		for _, team := range teams {
			r, more := c.first(team, writer, v)
			pairs = append(pairs, more...)
			if r.Team != "" {
				out[team] = c.way(team, r.Team)
			}
		}
		if len(pairs) > 0 {
			return unasked{pairs}
		}
		return nil
	})
	return out, err
}

// Waits is what a read of waiting mail found: the pieces, whether there
// may be more, and where a next read goes on from.
type Waits struct {
	Pieces []Piece
	More   bool
	At     listfilter.Cursor
}

// Received answers up to size pieces that whoever is at address
// receives and nobody answered, the oldest first, after the one after
// names. It looks through MaxScanned at most, so it may answer fewer
// and still say that there may be more. Holder is empty where the one
// who took a piece can no longer receive it.
func (s *Service) Received(ctx context.Context, org grn.GRN, who string, size int, after listfilter.Cursor, ask Ask) (Waits, error) {
	address, err := s.addressOf(ctx, Party{GRN: who})
	if err != nil {
		return Waits{}, err
	}
	out, err := s.received(ctx, org, address, size, after, ask)
	if err != nil || len(out.Pieces) == 0 {
		return out, err
	}
	ids := make([]string, len(out.Pieces))
	for i, p := range out.Pieces {
		ids[i] = p.ID
	}
	bodies, err := s.Bodies(ctx, org, ids)
	if err != nil {
		return Waits{}, err
	}
	// One that went with its writer since it was found is not there.
	out.Pieces = slices.DeleteFunc(out.Pieces, func(p Piece) bool { _, there := bodies[p.ID]; return !there })
	for i, p := range out.Pieces {
		out.Pieces[i].Body, out.Pieces[i].Outside = bodies[p.ID].Body, bodies[p.ID].Outside
	}
	return out, nil
}

// received is Received without the bodies, which are read of no piece
// that is passed over.
func (s *Service) received(ctx context.Context, org grn.GRN, address string, size int, after listfilter.Cursor, ask Ask) (Waits, error) {
	c, err := s.Chart(ctx, org)
	if err != nil {
		return Waits{}, err
	}
	out := Waits{At: after}
	sel := c.selection(address)
	v := verdicts{}
	for looked := 0; looked < MaxScanned; {
		rows, err := s.Waiting(ctx, org, sel, listfilter.Filter{Limit: scanned, After: out.At})
		if err != nil {
			return Waits{}, err
		}
		receivers := make([]Receiver, len(rows))
		err = v.settled(ctx, ask, func() error {
			var pairs []Pair
			for i, p := range rows {
				r, more := c.of(p, v)
				receivers[i], pairs = r, append(pairs, more...)
			}
			if len(pairs) > 0 {
				return unasked{pairs}
			}
			return nil
		})
		if err != nil {
			return Waits{}, err
		}
		for i, p := range rows {
			if receivers[i].has(address) {
				if len(out.Pieces) == size {
					out.More = true
					return out, nil
				}
				out.Pieces = append(out.Pieces, freed(p, receivers[i]))
			}
			out.At = listfilter.At(p.CreatedAt, p.ID)
		}
		if len(rows) < scanned {
			return out, nil
		}
		looked += len(rows)
	}
	out.More = true
	return out, nil
}

// freed is p with no holder where the one it has does not receive it.
func freed(p Piece, r Receiver) Piece {
	if !r.has(p.Holder) {
		p.Holder, p.HolderName, p.HeldAt = "", "", time.Time{}
	}
	return p
}

// mayAnswer says whether whoever is at address may take p: they receive
// it, nobody answered it, and nobody who receives it too holds it. One
// they do not receive is not there.
func (v verdicts) mayAnswer(c Chart, p Piece, address string) error {
	r, pairs := c.of(p, v)
	switch {
	case len(pairs) > 0:
		return unasked{pairs}
	case !r.has(address):
		return ErrNotFound
	case !p.AnsweredAt.IsZero():
		return ErrAnswered
	}
	if held := freed(p, r).Holder; held != "" && held != address {
		return ErrHeld
	}
	return nil
}

// addressOf is where who, a caller, receives.
func (s *Service) addressOf(ctx context.Context, who Party) (string, error) {
	if !who.IsBot() {
		return who.GRN, nil
	}
	return s.Address(ctx, who.GRN)
}

// Hold takes the piece for who, once.
func (s *Service) Hold(ctx context.Context, org grn.GRN, id string, who Party, ask Ask) (Piece, error) {
	v := verdicts{}
	address, err := s.addressOf(ctx, who)
	if err != nil {
		return Piece{}, err
	}
	var held Piece
	err = v.settled(ctx, ask, func() error {
		var err error
		held, err = s.Take(ctx, org, id, address, func(c Chart, p Piece) error { return v.mayAnswer(c, p, address) })
		return err
	})
	return held, err
}

// Respond stores who's answer to the piece, taking it as Hold does.
// authorize is asked whether who may write to its writer, once it is
// known that who may answer it.
func (s *Service) Respond(
	ctx context.Context, org grn.GRN, id string, who Party, body string, ask Ask, authorize func(writer Party) error,
) (Answer, error) {
	v := verdicts{}
	address, err := s.addressOf(ctx, who)
	if err != nil {
		return Answer{}, err
	}
	p, err := s.Piece(ctx, org, id)
	if err != nil {
		return Answer{}, err
	}
	err = v.settled(ctx, ask, func() error {
		c, err := s.Chart(ctx, org)
		if err != nil {
			return err
		}
		return v.mayAnswer(c, p, address)
	})
	if err != nil {
		return Answer{}, err
	}
	// Nobody reads an answer to one who is gone. It is stored so that the
	// piece waits no longer.
	if !p.Writer.gone() {
		if err := authorize(p.Writer); err != nil {
			return Answer{}, err
		}
	}
	var answer Answer
	err = v.settled(ctx, ask, func() error {
		var err error
		answer, err = s.Reply(ctx, org, id, address, who, body, func(c Chart, p Piece) error { return v.mayAnswer(c, p, address) })
		return err
	})
	return answer, err
}
