package api

import (
	"encoding/json"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// groupView is a group with where it stands (ADR-0394 decision 15). The
// pinned api module has no member for that yet, so it is said here.
type groupView struct {
	apigen.Group
	Parent *string  `json:"parent"`
	Path   []string `json:"path"`
}

// groupPageView is apigen.GroupPage of groupView.
type groupPageView struct {
	Groups        []groupView `json:"groups"`
	NextPageToken *string     `json:"nextPageToken,omitempty"`
}

// groupCreate and groupPatch are the bodies with the place they name. In
// a patch, a place that is absent is empty here and one that is null is
// not.
type groupCreate struct {
	apigen.GroupCreate
	Parent *string `json:"parent"`
}

type groupPatch struct {
	apigen.GroupPatch
	Parent json.RawMessage `json:"parent"`
}

// parentPatch reads where a patch moves the group: nil where it does not,
// and zero for the top.
func (p groupPatch) parentPatch() (*grn.GRN, error) {
	if len(p.Parent) == 0 {
		return nil, nil
	}
	var named *string
	if err := json.Unmarshal(p.Parent, &named); err != nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "parent is a GRN or null")
	}
	parent, err := parentGRN(named)
	return &parent, err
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
	err := s.authorizeOn(r, orgGRN(orgSlug), parent, u, org.ActionGroupUpdate)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return org.ErrGroupParentNotFound
	}
	return err
}

// groupViews renders groups with those of grants that are their own and
// where c sees each stand. The groups above are asked about as a list
// asks, and one c may not read ends the path beneath it: the group under
// it stands at the top for c, with no sign that it does not.
func (s *Server) groupViews(r *http.Request, c *caller, groups []*org.Group, grants []*org.GroupGrant) ([]groupView, error) {
	under := make([]grn.GRN, 0, len(groups))
	for _, g := range groups {
		if !g.Parent.IsZero() {
			under = append(under, g.GRN)
		}
	}
	above := map[grn.GRN][]org.GroupRef{}
	readable := map[grn.GRN]bool{}
	if len(under) > 0 {
		var err error
		if above, err = s.orgs.GroupsAbove(r.Context(), under...); err != nil {
			return nil, err
		}
		var named []grn.GRN
		for _, refs := range above {
			for _, ref := range refs {
				named = append(named, ref.GRN)
			}
		}
		if readable, err = readableSet(s, r, c, org.ActionGroupRead, named); err != nil {
			return nil, err
		}
	}
	out := make([]groupView, 0, len(groups))
	for _, g := range groups {
		v := groupView{Group: groupToAPI(g, grants), Path: []string{}}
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
func (s *Server) groupWithGrants(r *http.Request, c *caller, g *org.Group) (groupView, error) {
	grants, err := s.orgs.ListGroupGrants(r.Context(), g.GRN)
	if err != nil {
		return groupView{}, err
	}
	views, err := s.groupViews(r, c, []*org.Group{g}, grants)
	if err != nil {
		return groupView{}, err
	}
	return views[0], nil
}
