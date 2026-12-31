package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// parentPatch reads where a patch moves the group: nil where it does not,
// and zero for the top.
func parentPatch(p apigen.GroupPatch) (*grn.GRN, error) {
	named, err := textPatch(p.Parent, "parent")
	if err != nil || named == nil {
		return nil, err
	}
	if *named == "" && string(p.Parent) == "null" {
		return &grn.GRN{}, nil
	}
	parent, err := grn.Parse(*named)
	return &parent, err
}

// contactPatch reads whom a patch names to receive the group's mail, by
// the address they are kept under: nil where it says nothing of it, and
// empty for nobody. One c may not see is refused as one who cannot
// receive.
func (s *Server) contactPatch(r *http.Request, c *caller, p apigen.GroupPatch) (*string, error) {
	named, err := textPatch(p.Contact, "contact")
	if err != nil || named == nil || string(p.Contact) == "null" {
		return named, err
	}
	if s.contacts == nil {
		return nil, errNoContacts
	}
	looked, err := s.contacts.Lookup(r.Context(), c.org, s.contactCaller(c), []string{*named})
	if err != nil {
		return nil, err
	}
	found, ok := looked.At[*named]
	if !ok {
		return nil, org.ErrGroupContact
	}
	return &found.ID, nil
}

// parentGRN reads the parent a body names, zero for none.
func parentGRN(named *string) (grn.GRN, error) {
	if named == nil {
		return grn.GRN{}, nil
	}
	return grn.Parse(*named)
}

// authorizeParent holds that u may put a group under parent: whoever may
// change a group agrees to what stands under it (ADR-0394 decision 16).
// One that is no group of the organization is refused by its GRN alone,
// and one the organization does not have as a caller who may change every
// group of it is told.
func (s *Server) authorizeParent(r *http.Request, orgSlug string, u *user.User, parent grn.GRN) error {
	if parent != groupGRN(orgSlug, parent.Identifier) {
		return org.ErrGroupParentNotFound
	}
	if err := s.restsOn(r, parent); err != nil {
		return err
	}
	err := s.authorizeOn(r, orgGRN(orgSlug), parent, u, org.ActionGroupUpdate)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return org.ErrGroupParentNotFound
	}
	return err
}

// groupViews renders groups with those of grants that are their own and
// where c sees each stand, and with whom one names as its contact where
// c may change it, and who receives what c sends it. The groups above
// are asked about as a list asks, and one c may not read ends the path
// beneath it: the group under it stands at the top for c, with no sign
// that it does not.
func (s *Server) groupViews(r *http.Request, c *caller, groups []*org.Group, grants []*org.GroupGrant) ([]apigen.Group, error) {
	named := make([]grn.GRN, len(groups))
	under := make([]grn.GRN, 0, len(groups))
	for i, g := range groups {
		named[i] = g.GRN
		if !g.Parent.IsZero() {
			under = append(under, g.GRN)
		}
	}
	faces, err := s.orgs.GroupFaces(r.Context(), named...)
	if err != nil {
		return nil, err
	}
	var asked []grn.GRN
	for g, face := range faces {
		if face.Contact != nil {
			asked = append(asked, g)
		}
	}
	changed, err := readableSet(s, r, c, org.ActionGroupUpdate, asked)
	if err != nil {
		return nil, err
	}
	above := map[grn.GRN][]org.GroupRef{}
	readable := map[grn.GRN]bool{}
	if len(under) > 0 {
		if above, err = s.orgs.GroupsAbove(r.Context(), under...); err != nil {
			return nil, err
		}
		named = nil
		for _, refs := range above {
			for _, ref := range refs {
				named = append(named, ref.GRN)
			}
		}
		if readable, err = readableSet(s, r, c, org.ActionGroupRead, named); err != nil {
			return nil, err
		}
	}
	ids := make([]string, len(groups))
	for i, g := range groups {
		ids[i] = g.GRN.String()
	}
	received, err := s.receivers(r.Context(), c, ids)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.Group, 0, len(groups))
	for _, g := range groups {
		v := groupToAPI(g, grants)
		v.ReceivedBy = received[g.GRN.String()]
		v.About = given(faces[g.GRN].About)
		if contact := faces[g.GRN].Contact; contact != nil && changed[g.GRN] {
			v.Contact = &apigen.GroupContact{Id: contact.ID, Name: given(contact.Name), Receives: contact.Receives}
		}
		for i, ref := range above[g.GRN] {
			if !readable[ref.GRN] {
				break
			}
			if i == 0 {
				parent := ref.GRN.String()
				v.Parent = &parent
			}
			v.Path = append([]string{ref.Name}, v.Path...)
		}
		out = append(out, v)
	}
	return out, nil
}

// groupWithGrants renders one group with the grants it holds and where c
// sees it stand.
func (s *Server) groupWithGrants(r *http.Request, c *caller, g *org.Group) (apigen.Group, error) {
	grants, err := s.orgs.ListGroupGrants(r.Context(), g.GRN)
	if err != nil {
		return apigen.Group{}, err
	}
	views, err := s.groupViews(r, c, []*org.Group{g}, grants)
	if err != nil {
		return apigen.Group{}, err
	}
	return views[0], nil
}
