package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// The types of the things the log names that have no constant of their
// own, made of the bare identifiers org_changes holds.
const (
	accessInvitation = "invitation"
	accessProduct    = "product"
	accessConnection = "connection"
	accessMail       = "mail"
	accessReference  = "reference"
	// A service an organization turns on, named as the contract names it.
	accessService = "service"
)

// accessThing is what the reader may be told of a thing.
type accessThing struct {
	// readable says the reader may read it, and so be told which it is.
	readable bool
	// name is as it is now, empty where it is gone or has none.
	name string
	// gone says it is no longer there, so that a row's held name stands.
	gone bool
}

// accessSource is how the things of one type are named and by what the
// reader reads them.
type accessSource struct {
	// action is decided on the organization, or on each thing where
	// each is set.
	action string
	each   bool
	// on is what a thing is asked about where that is not itself.
	on map[grn.GRN]grn.GRN
	// all answers the names of the things of the type there are now,
	// those of asked among them.
	all func(ctx context.Context, asked []grn.GRN) (map[grn.GRN]string, error)
}

// accessNames answers which of the things a page of the access log
// mentions its reader may read, and by what names (ADR-0473
// decision 12).
type accessNames struct {
	s     *Server
	r     *http.Request
	c     *caller
	known map[grn.GRN]accessThing
}

func newAccessNames(s *Server, r *http.Request, c *caller) *accessNames {
	return &accessNames{s: s, r: r, c: c, known: map[grn.GRN]accessThing{}}
}

// of answers what the reader may be told of g, which read has been
// given.
func (n *accessNames) of(g grn.GRN) accessThing { return n.known[g] }

// read learns of the things of grns.
func (n *accessNames) read(grns []grn.GRN) error {
	byType := map[string][]grn.GRN{}
	for _, g := range grns {
		if _, ok := n.known[g]; ok || g.IsZero() {
			continue
		}
		n.known[g] = accessThing{}
		byType[g.ServiceType] = append(byType[g.ServiceType], g)
	}
	for serviceType, asked := range byType {
		if err := n.readType(serviceType, asked); err != nil {
			return err
		}
	}
	return nil
}

func (n *accessNames) readType(serviceType string, asked []grn.GRN) error {
	if serviceType == serviceTypeDocument {
		return n.readPages(asked)
	}
	if serviceType == serviceTypePolicy {
		return n.readPolicies(asked)
	}
	source := n.source(serviceType)
	if source.action == "" {
		return nil
	}
	may, err := n.s.allows(n.r, n.c, n.c.org, source.action)
	if err != nil {
		return err
	}
	if !may && !source.each {
		return nil
	}
	var names map[grn.GRN]string
	if source.all != nil {
		if names, err = source.all(n.r.Context(), asked); err != nil {
			return err
		}
	}
	probe := func(g grn.GRN) grn.GRN {
		if on, ok := source.on[g]; ok {
			return on
		}
		return g
	}
	var there []grn.GRN
	for _, g := range asked {
		if _, ok := names[g]; ok {
			there = append(there, g)
		}
	}
	gone := may
	if source.each {
		// A thing that is gone is named only to a reader who may read
		// every thing of its kind there is (ADR-0473 decision 12).
		checked := there
		if may && len(there) < len(asked) {
			checked = make([]grn.GRN, 0, len(names))
			for g := range names {
				checked = append(checked, g)
			}
		}
		allowed, err := visible(n.s, n.r, n.c, source.action, checked, probe)
		if err != nil {
			return err
		}
		set := make(map[grn.GRN]bool, len(allowed))
		for _, g := range allowed {
			set[g] = true
		}
		gone = may && len(allowed) == len(checked)
		for _, g := range there {
			if set[g] {
				n.known[g] = accessThing{readable: true, name: names[g]}
			}
		}
	} else {
		for _, g := range there {
			n.known[g] = accessThing{readable: true, name: names[g]}
		}
	}
	for _, g := range asked {
		if _, ok := names[g]; !ok && gone {
			n.known[g] = accessThing{readable: true, gone: true}
		}
	}
	return nil
}

// source is how the things of serviceType are read. A type the log
// cannot name has none, and a line of one says its kind alone.
func (n *accessNames) source(serviceType string) accessSource {
	s, orgGRN := n.s, n.c.org
	id := orgGRN.Identifier
	switch serviceType {
	case user.ServiceType:
		return accessSource{action: org.ActionOrgMemberList, all: func(ctx context.Context, asked []grn.GRN) (map[grn.GRN]string, error) {
			members, err := s.orgs.ListMembers(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			grns := slices.Clone(asked)
			for _, m := range members {
				grns = append(grns, m.User)
			}
			users, err := s.users.ListByGRNs(ctx, grns)
			if err != nil {
				return nil, err
			}
			out := make(map[grn.GRN]string, len(users))
			for _, u := range users {
				out[u.GRN] = naming.OfPerson(u.Nickname)
			}
			return out, nil
		}}
	case grn.ServiceTypeOrg:
		return accessSource{action: org.ActionOrgRead, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			o, err := s.orgs.GetOrg(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			return map[grn.GRN]string{o.GRN: o.Name}, nil
		}}
	case bot.ServiceType:
		return accessSource{action: org.ActionBotRead, each: true, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			declared, err := s.bots.ListByOrg(ctx, orgGRN, listfilter.Filter{})
			if err != nil {
				return nil, err
			}
			out := map[grn.GRN]string{}
			for _, b := range declared {
				out[b.GRN] = string(b.Name)
			}
			if s.registrations == nil {
				return out, nil
			}
			registered, err := s.registrations.ListAll(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			for _, b := range registered {
				out[b.GRN] = b.Name
			}
			return out, nil
		}}
	case seat.ServiceType:
		return accessSource{action: org.ActionBotRead, each: true, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			out := map[grn.GRN]string{}
			if s.seats == nil {
				return out, nil
			}
			seats, err := s.seats.List(ctx, orgGRN, listfilter.Filter{})
			if err != nil {
				return nil, err
			}
			for _, st := range seats {
				out[st.GRN] = st.Last.Name
			}
			return out, nil
		}}
	case org.ServiceTypeGroup:
		return accessSource{action: org.ActionGroupRead, each: true, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			groups, err := s.orgs.ListGroups(ctx, orgGRN, listfilter.Filter{})
			if err != nil {
				return nil, err
			}
			out := make(map[grn.GRN]string, len(groups))
			for _, g := range groups {
				out[g.GRN] = g.Name
			}
			return out, nil
		}}
	case org.ServiceTypeProject:
		return accessSource{action: org.ActionProjectRead, each: true, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			projects, err := s.orgs.ListProjects(ctx, orgGRN, listfilter.Filter{})
			if err != nil {
				return nil, err
			}
			out := make(map[grn.GRN]string, len(projects))
			for _, p := range projects {
				out[p.GRN] = p.Name
			}
			return out, nil
		}}
	case app.AppType, app.InstallationType:
		return accessSource{action: org.ActionAppRead, all: n.apps}
	case app.InstanceType:
		on := map[grn.GRN]grn.GRN{}
		return accessSource{action: org.ActionInstanceRead, each: true, on: on, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			out := map[grn.GRN]string{}
			if s.apps == nil {
				return out, nil
			}
			installations, err := s.apps.records.ListInstallations(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			for _, inst := range installations {
				instances, err := s.apps.records.ListInstances(ctx, inst.GRN)
				if err != nil {
					return nil, err
				}
				for _, i := range instances {
					out[i.GRN], on[i.GRN] = i.Name, inst.GRN
				}
			}
			return out, nil
		}}
	case operator.ServiceType:
		return accessSource{action: org.ActionOperatorRead, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			operators, err := s.operators.ListByOrg(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			out := make(map[grn.GRN]string, len(operators))
			for _, o := range operators {
				out[o.GRN] = o.Name
			}
			return out, nil
		}}
	case accessProduct:
		return accessSource{action: org.ActionProductRead, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			out := map[grn.GRN]string{}
			if s.products == nil {
				return out, nil
			}
			products, err := s.products.List(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			for _, p := range products {
				out[grn.New(id, accessProduct, p.ID)] = p.Name
			}
			return out, nil
		}}
	case accessConnection:
		return accessSource{action: org.ActionOrgRead, all: func(ctx context.Context, _ []grn.GRN) (map[grn.GRN]string, error) {
			out := map[grn.GRN]string{}
			if s.connections == nil {
				return out, nil
			}
			records, err := s.connections.List(ctx, orgGRN)
			if err != nil {
				return nil, err
			}
			for _, c := range records {
				out[grn.New(id, accessConnection, c.Name)] = c.Name
			}
			return out, nil
		}}
	case accessService:
		// A service is there in every organization, and its name is the
		// contract's.
		return accessSource{action: org.ActionOrgRead, all: func(_ context.Context, asked []grn.GRN) (map[grn.GRN]string, error) {
			out := make(map[grn.GRN]string, len(asked))
			for _, g := range asked {
				out[g] = g.Identifier
			}
			return out, nil
		}}
	case accessInvitation:
		return accessSource{action: org.ActionOrgMemberList}
	}
	return accessSource{}
}

// apps names the organization's own apps, its installations and the
// apps of those, among asked and all there are.
func (n *accessNames) apps(ctx context.Context, asked []grn.GRN) (map[grn.GRN]string, error) {
	out := map[grn.GRN]string{}
	if n.s.apps == nil {
		return out, nil
	}
	records := n.s.apps.records
	own, err := records.ListApps(ctx, n.c.org)
	if err != nil {
		return nil, err
	}
	for _, a := range own {
		out[a.GRN] = a.Name
	}
	installations, err := records.ListInstallations(ctx, n.c.org)
	if err != nil {
		return nil, err
	}
	for _, inst := range installations {
		a, err := records.GetApp(ctx, inst.App)
		if err != nil {
			return nil, err
		}
		out[a.GRN], out[inst.GRN] = a.Name, a.Name
	}
	return out, nil
}

// readPages names pages as the pages themselves are read. A page that
// is gone is named to nobody: there is no reading of every page to hold
// its reader to.
func (n *accessNames) readPages(asked []grn.GRN) error {
	if n.s.cowork == nil {
		return nil
	}
	allowed, err := visible(n.s, n.r, n.c, org.ActionDocumentRead, asked, func(g grn.GRN) grn.GRN { return g })
	if err != nil {
		return err
	}
	ids := make([]string, len(allowed))
	for i, g := range allowed {
		ids[i] = g.Identifier
	}
	titles, err := n.s.cowork.PageTitles(n.r.Context(), n.c.org, ids)
	if err != nil {
		return err
	}
	for _, g := range allowed {
		if title, ok := titles[g.Identifier]; ok {
			n.known[g] = accessThing{readable: true, name: title}
		}
	}
	return nil
}

// readPolicies names rules to a reader the policy service lists them
// to.
func (n *accessNames) readPolicies(asked []grn.GRN) error {
	may, names, err := n.policies()
	if err != nil || !may {
		return err
	}
	for _, g := range asked {
		name, ok := names[g]
		n.known[g] = accessThing{readable: true, name: name, gone: !ok}
	}
	return nil
}

// policies answers whether the reader may read the organization's
// rules, and their names where so.
func (n *accessNames) policies() (bool, map[grn.GRN]string, error) {
	may, err := n.s.allows(n.r, n.c, n.c.org, org.ActionPolicyRead)
	if err != nil || !may || n.s.policyRelay == nil {
		return false, nil, err
	}
	listed, err := n.s.policyRelay.List(n.r.Context(), n.c.user.GRN, n.c.org)
	if err != nil {
		return false, nil, err
	}
	names := make(map[grn.GRN]string, len(listed))
	for _, p := range listed {
		names[grn.New(n.c.org.Identifier, serviceTypePolicy, p.ID)] = p.Name
	}
	return true, names, nil
}

// named answers the things the reader may read whose name holds text,
// at most max of them, and whether there were more.
func (n *accessNames) named(text string, max int) ([]grn.GRN, bool, error) {
	needle := strings.ToLower(text)
	matches := func(name string) bool { return strings.Contains(strings.ToLower(name), needle) }
	var found []grn.GRN
	for _, serviceType := range []string{user.ServiceType, grn.ServiceTypeOrg, bot.ServiceType, seat.ServiceType,
		org.ServiceTypeGroup, org.ServiceTypeProject, app.AppType, app.InstanceType, operator.ServiceType,
		accessProduct, accessConnection} {
		source := n.source(serviceType)
		may, err := n.s.allows(n.r, n.c, n.c.org, source.action)
		if err != nil {
			return nil, false, err
		}
		if !may && !source.each {
			continue
		}
		names, err := source.all(n.r.Context(), nil)
		if err != nil {
			return nil, false, err
		}
		var matched []grn.GRN
		for g, name := range names {
			if matches(name) {
				matched = append(matched, g)
			}
		}
		if err := n.read(matched); err != nil {
			return nil, false, err
		}
		for _, g := range matched {
			if n.of(g).readable {
				found = append(found, g)
			}
		}
	}
	_, policies, err := n.policies()
	if err != nil {
		return nil, false, err
	}
	for g, name := range policies {
		if matches(name) {
			found = append(found, g)
		}
	}
	if n.s.cowork != nil {
		pages, err := document.Find(n.r.Context(), n.s.cowork, n.c.org, n.s.visible(n.r, n.c),
			func(p document.Node) bool { return matches(p.Title) }, max+1)
		if err != nil {
			return nil, false, err
		}
		for _, p := range pages {
			found = append(found, docOf(n.c.org, p.ID))
		}
	}
	slices.SortFunc(found, func(a, b grn.GRN) int { return strings.Compare(a.String(), b.String()) })
	found = slices.Compact(found)
	if len(found) > max {
		return found[:max], true, nil
	}
	return found, false, nil
}
