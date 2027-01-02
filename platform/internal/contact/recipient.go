package contact

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/contacts"
	"github.com/garamsh/garam/lib/grn"
)

// Place is where an entry stands among whom a caller may send a message:
// the latest written with first, then by name.
type Place struct {
	// At is when the caller and it last wrote each other, zero for never.
	At       time.Time
	Name, ID string
}

// Compare orders two places.
func (p Place) Compare(other Place) int {
	return cmp.Or(other.At.Compare(p.At), cmp.Compare(strings.ToLower(p.Name), strings.ToLower(other.Name)),
		cmp.Compare(p.Name, other.Name), cmp.Compare(p.ID, other.ID))
}

// Recipient is one the caller may send a message.
type Recipient struct {
	Contact
	LastAt time.Time
}

// Place is where r stands.
func (r Recipient) Place() Place { return Place{At: r.LastAt, Name: r.Name, ID: r.ID} }

// Recipients asks for a page of whom the caller may send a message.
type Recipients struct {
	// Named is text their name holds, whatever the case; empty for all.
	Named string
	// After is where the last page ended, nil at the start.
	After *Place
	Limit int
	// Latest is when the caller last wrote with each, by address or by a
	// bot's own GRN.
	Latest map[string]time.Time
}

// At answers the person or the bot at address, a member's bot by its
// seat's or by its own GRN, and false where the organization has none.
// A seat with no bot in it is one that is Vacant. It asks nothing of the
// caller.
func (s *Service) At(ctx context.Context, orgGRN grn.GRN, address string) (Entry, bool, error) {
	rows, err := s.store.Entries(ctx, orgGRN, Selection{Addresses: []string{address}})
	if err != nil {
		return Entry{}, false, err
	}
	for _, e := range rows {
		if e.Kind != Team && (e.ID == address || e.GRN == address) {
			return e, true, nil
		}
	}
	return Entry{}, false, nil
}

// Recipients answers up to q.Limit of the people and the bots the caller,
// a person, may send a message now, from q.After on (garam ADR-0498
// decision 7). Neither a team, a seat with no bot, one that is stopped
// nor the caller is among them.
func (s *Service) Recipients(ctx context.Context, orgGRN grn.GRN, c Caller, q Recipients) ([]Recipient, error) {
	v, err := s.view(ctx, orgGRN, c)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.Entries(ctx, orgGRN, Selection{Every: true})
	if err != nil {
		return nil, err
	}
	named := strings.ToLower(q.Named)
	var found []Recipient
	for _, e := range rows {
		v.rows[e.ID] = e
		if e.Kind == Team || e.Vacant() || e.Stopped || e.GRN == c.GRN || !strings.Contains(strings.ToLower(e.Name), named) {
			continue
		}
		r := Recipient{Contact: Contact{Entry: e}, LastAt: q.Latest[e.ID]}
		if at := q.Latest[e.GRN]; at.After(r.LastAt) {
			r.LastAt = at
		}
		if q.After == nil || r.Place().Compare(*q.After) > 0 {
			found = append(found, r)
		}
	}
	slices.SortFunc(found, func(a, b Recipient) int { return a.Place().Compare(b.Place()) })
	if err := v.learn(ctx, v.atFirst()); err != nil {
		return nil, err
	}
	var out []Recipient
	for round := range slices.Chunk(found, askedAtOnce) {
		var asked []Question
		for _, r := range round {
			asked = append(asked, v.messaging(r.Entry)...)
		}
		if err := v.learn(ctx, asked); err != nil {
			return nil, err
		}
		for _, r := range round {
			if !slices.ContainsFunc(v.messaging(r.Entry), func(q Question) bool { return !v.may(q) }) {
				out = append(out, r)
			}
		}
		if len(out) >= q.Limit {
			out = out[:q.Limit]
			break
		}
	}
	page := make([]contacts.Found, len(out))
	for i, r := range out {
		page[i].ID = r.ID
	}
	detailed, _, err := v.detail(ctx, page, false)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Contact = detailed[i]
	}
	return out, nil
}

// messaging are the questions that decide whether the caller may send e
// a message: of a bot what mailing it asks, and of a person whether the
// caller may see people and send a message in the organization.
func (v *view) messaging(e Entry) []Question {
	if e.Kind == Bot {
		return []Question{readBot(e.GRN)}
	}
	return []Question{readPeople(v.org), writeTo(v.org.String())}
}
