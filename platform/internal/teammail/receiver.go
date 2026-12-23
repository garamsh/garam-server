package teammail

import (
	"slices"

	"github.com/garamsh/garam-server/platform/internal/contact"
)

// Receiver is who receives a piece.
type Receiver struct {
	Received Received
	// Team is the one whose contact it is, empty for ByAdmins.
	Team string
	// Contact is that one's address, and People the owners and
	// administrators otherwise.
	Contact string
	People  []string
}

// has reports whether whoever is at address receives.
func (r Receiver) has(address string) bool {
	return address != "" && (r.Contact == address || slices.Contains(r.People, address))
}

// verdicts are what was answered of each pair.
type verdicts map[Pair]bool

// takes says whether what writer wrote may be shown to whom a team
// names, who is passed over otherwise as if nobody were named (ADR-0394
// decision 10). A pair nobody was asked about is known to be not known.
func (v verdicts) takes(writer, contact Party) (takes, known bool) {
	switch {
	case contact.GRN == "" || contact.GRN == writer.GRN:
		return false, true
	case !contact.IsBot():
		return true, true
	case writer.gone():
		return false, true
	}
	takes, known = v[Pair{writer, contact}]
	return takes, known
}

// above is who receives what writer wrote among the contacts of the
// team from and of those above it, and the owners and administrators
// past them. The pairs it answers must be asked about first; there are
// none where the receiver is decided.
func (c Chart) above(from string, writer Party, v verdicts) (Receiver, []Pair) {
	var ask []Pair
	for at := from; at != ""; at = c.Teams[at].Parent {
		contacted := c.Teams[at].Contact
		takes, known := v.takes(writer, contacted)
		switch {
		case !known:
			// The rest of the way is asked about with it, so that one
			// round of asking is enough.
			ask = append(ask, Pair{writer, contacted})
		case takes && len(ask) > 0:
			return Receiver{}, ask
		case takes:
			return Receiver{Received: ByAbove, Team: at, Contact: contact.AddressOf(contacted.GRN)}, nil
		}
	}
	if len(ask) > 0 {
		return Receiver{}, ask
	}
	return c.admins(writer), nil
}

// admins are the owners and administrators but for the writer.
func (c Chart) admins(writer Party) Receiver {
	return Receiver{Received: ByAdmins, People: slices.DeleteFunc(slices.Clone(c.Admins), func(p string) bool { return p == writer.GRN })}
}

// first is who receives a piece of writer's to team that is stored now.
func (c Chart) first(team string, writer Party, v verdicts) (Receiver, []Pair) {
	r, ask := c.above(team, writer, v)
	if r.Team == team {
		r.Received = ByTeam
	}
	return r, ask
}

// of is who receives p now: the team's own contact, whoever they are by
// now; else, for one that came while the team had a contact of its own,
// whoever stands above; else who received it when it was stored, and
// the owners and administrators where that one no longer can (garam
// ADR-0411).
func (c Chart) of(p Piece, v verdicts) (Receiver, []Pair) {
	own := c.Teams[p.Team].Contact
	takes, known := v.takes(p.Writer, own)
	switch {
	case !known:
		return Receiver{}, []Pair{{p.Writer, own}}
	case takes:
		return Receiver{Received: ByTeam, Team: p.Team, Contact: contact.AddressOf(own.GRN)}, nil
	case p.Received == ByTeam:
		return c.above(c.Teams[p.Team].Parent, p.Writer, v)
	}
	if p.Received == ByAbove && p.ViaReceives {
		takes, known := v.takes(p.Writer, p.ViaContact)
		if !known {
			return Receiver{}, []Pair{{p.Writer, p.ViaContact}}
		}
		if takes {
			return Receiver{Received: ByAbove, Team: p.Via, Contact: contact.AddressOf(p.ViaContact.GRN)}, nil
		}
	}
	return c.admins(p.Writer), nil
}

// selection is which pieces whoever is at address may receive, of which
// of says the rest.
func (c Chart) selection(address string) Selection {
	if slices.Contains(c.Admins, address) {
		return Selection{Every: true}
	}
	sel := Selection{Via: address}
	for id := range c.Teams {
		for at := id; at != ""; at = c.Teams[at].Parent {
			if contacted := c.Teams[at].Contact; contacted.GRN != "" && contact.AddressOf(contacted.GRN) == address {
				sel.Teams = append(sel.Teams, id)
				break
			}
		}
	}
	slices.Sort(sel.Teams)
	return sel
}
