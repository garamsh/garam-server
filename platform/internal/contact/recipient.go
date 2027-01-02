package contact

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam/lib/contacts"
	"github.com/garamsh/garam/lib/grn"
)

// Place is where an entry stands among whom a caller may send a message:
// the latest written with first, then by name, and one with none to show
// after those with one.
type Place struct {
	// At is when the caller and it last wrote each other, zero for never.
	At       time.Time
	Name, ID string
}

// Compare orders two places.
func (p Place) Compare(other Place) int {
	return cmp.Or(other.At.Compare(p.At), cmp.Compare(nameless(p.Name), nameless(other.Name)),
		cmp.Compare(strings.ToLower(p.Name), strings.ToLower(other.Name)),
		cmp.Compare(p.Name, other.Name), cmp.Compare(p.ID, other.ID))
}

func nameless(name string) int {
	if name == "" {
		return 1
	}
	return 0
}

// fold is a name as a search compares it: without what is not seen, and
// with width, composition and case set aside.
func fold(s string) string {
	return strings.TrimSpace(strings.ToLower(norm.NFKC.String(naming.Shown(s))))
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
	// Named is text their name holds, however it is typed; empty for all.
	Named string
	// After is where the last page ended, nil at the start. Its name is
	// not read: it is the one the entry has now.
	After *Place
	Limit int
	// Latest is when the caller last wrote with each, by address.
	Latest map[string]time.Time
}

// Reachable is a page of whom a caller may send a message.
type Reachable struct {
	Recipients []Recipient
	view       *view
}

// Detail adds to some of r's recipients what else the caller may be told
// of them, which is not read for those a page leaves out.
func (r Reachable) Detail(ctx context.Context, some []Recipient) error {
	page := make([]contacts.Found, len(some))
	for i, one := range some {
		page[i].ID = one.ID
	}
	detailed, _, err := r.view.detail(ctx, page, false)
	if err != nil {
		return err
	}
	for i := range some {
		some[i].Contact = detailed[i]
	}
	return nil
}

// Recipients answers up to q.Limit of the people the caller, a person,
// may send a message now, from q.After on (garam ADR-0498 decision 7).
// Neither the caller nor one that is suspended is among them.
func (s *Service) Recipients(ctx context.Context, orgGRN grn.GRN, c Caller, q Recipients) (Reachable, error) {
	v, err := s.view(ctx, orgGRN, c)
	if err != nil {
		return Reachable{}, err
	}
	rows, err := s.store.Entries(ctx, orgGRN, Selection{Every: true, PeopleOnly: true})
	if err != nil {
		return Reachable{}, err
	}
	for _, e := range rows {
		v.rows[e.ID] = e
	}
	past := after(q.After, v.rows)
	named := fold(q.Named)
	var found []Recipient
	for _, e := range rows {
		if e.Stopped || e.GRN == c.GRN || !strings.Contains(fold(e.Name), named) {
			continue
		}
		r := Recipient{Contact: Contact{Entry: e}, LastAt: q.Latest[e.ID]}
		if past(r.Place()) {
			found = append(found, r)
		}
	}
	slices.SortFunc(found, func(a, b Recipient) int { return a.Place().Compare(b.Place()) })
	if err := v.learn(ctx, v.atFirst()); err != nil {
		return Reachable{}, err
	}
	// Every person is asked about alike: on the organization, not on one
	// of them.
	asked := []Question{readPeople(v.org), writeTo(v.org.String())}
	if err := v.learn(ctx, asked); err != nil {
		return Reachable{}, err
	}
	if slices.ContainsFunc(asked, func(q Question) bool { return !v.may(q) }) {
		return Reachable{view: v}, nil
	}
	return Reachable{Recipients: found[:min(len(found), q.Limit)], view: v}, nil
}

// after answers whether a place is past last, where the page before
// ended. Where the entry last was is gone, all who were last written
// with at its time are past it: a line may repeat and none is lost.
func after(last *Place, rows map[string]Entry) func(Place) bool {
	if last == nil {
		return func(Place) bool { return true }
	}
	e, here := rows[last.ID]
	if !here {
		return func(p Place) bool { return !p.At.After(last.At) }
	}
	was := Place{At: last.At, Name: e.Name, ID: last.ID}
	return func(p Place) bool { return p.Compare(was) > 0 }
}
