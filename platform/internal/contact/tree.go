package contact

import "slices"

// tree is an organization's teams by which stands under which.
type tree struct {
	groups  map[string]Group
	beneath map[string][]string
}

// newTree holds groups, a team whose parent is none of them at the top.
func newTree(groups []Group) *tree {
	t := &tree{groups: make(map[string]Group, len(groups)), beneath: map[string][]string{}}
	for _, g := range groups {
		t.groups[g.ID] = g
	}
	for _, g := range groups {
		if _, ok := t.groups[g.Parent]; !ok {
			g.Parent = ""
			t.groups[g.ID] = g
		}
		t.beneath[g.Parent] = append(t.beneath[g.Parent], g.ID)
	}
	return t
}

// read is the tree of the teams the caller may read: it is cut at each
// it may not, and what stood under that one is at the top (ADR-0409
// decision 2).
func (t *tree) read(may func(id string) bool) *tree {
	var kept []Group
	for id, g := range t.groups {
		if may(id) {
			kept = append(kept, g)
		}
	}
	return newTree(kept)
}

// above answers the teams above id, the nearest first.
func (t *tree) above(id string) []string {
	var up []string
	for at := t.groups[id].Parent; at != "" && !slices.Contains(up, at); at = t.groups[at].Parent {
		up = append(up, at)
	}
	return up
}

// path is the names of the teams above id, the top one first, as far up
// as the caller may read each.
func (t *tree) path(id string, may func(id string) bool) []string {
	names := []string{}
	for _, up := range t.above(id) {
		if !may(up) {
			break
		}
		names = append(names, t.groups[up].Name)
	}
	slices.Reverse(names)
	return names
}

// under answers every team beneath id.
func (t *tree) under(id string) []string {
	var all []string
	seen := map[string]bool{id: true}
	for next := []string{id}; len(next) > 0; next = next[1:] {
		for _, child := range t.beneath[next[0]] {
			if !seen[child] {
				seen[child] = true
				all, next = append(all, child), append(next, child)
			}
		}
	}
	return all
}

// side is where a near team stands from the caller's, the nearest
// first.
type side int

const (
	sideAbove side = iota
	sideBeneath
	sideBeside
	sideElsewhere
)

// near answers the teams directly above, beneath and beside each of
// own. Teams at the top stand beside each other, and a caller in none
// is near those.
func (t *tree) near(own []string) map[string]side {
	sides := map[string]side{}
	add := func(id string, s side) {
		if was, ok := sides[id]; !ok || s < was {
			sides[id] = s
		}
	}
	if len(own) == 0 {
		for _, id := range t.beneath[""] {
			add(id, sideBeside)
		}
	}
	for _, id := range own {
		parent := t.groups[id].Parent
		if parent != "" {
			add(parent, sideAbove)
		}
		for _, child := range t.beneath[id] {
			add(child, sideBeneath)
		}
		for _, sibling := range t.beneath[parent] {
			if sibling != id {
				add(sibling, sideBeside)
			}
		}
	}
	return sides
}
