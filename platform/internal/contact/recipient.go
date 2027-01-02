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
	// Latest is when the caller last wrote with each, by address.
	Latest map[string]time.Time
}

// Recipients answers up to q.Limit of the people the caller, a person,
// may send a message now, from q.After on (garam ADR-0498 decision 7).
// Neither the caller nor one that is suspended is among them.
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
		if e.Kind != Person || e.Stopped || e.GRN == c.GRN || !strings.Contains(strings.ToLower(e.Name), named) {
			continue
		}
		r := Recipient{Contact: Contact{Entry: e}, LastAt: q.Latest[e.ID]}
		if q.After == nil || r.Place().Compare(*q.After) > 0 {
			found = append(found, r)
		}
	}
	slices.SortFunc(found, func(a, b Recipient) int { return a.Place().Compare(b.Place()) })
	if err := v.learn(ctx, v.atFirst()); err != nil {
		return nil, err
	}
	// Every person is asked about alike: on the organization, not on one
	// of them.
	asked := []Question{readPeople(v.org), writeTo(v.org.String())}
	if err := v.learn(ctx, asked); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(asked, func(q Question) bool { return !v.may(q) }) {
		return nil, nil
	}
	out := found[:min(len(found), q.Limit)]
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
