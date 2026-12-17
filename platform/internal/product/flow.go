package product

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Family is an item with what a move reads of it: its parent and its
// siblings, the parent's other sub-items.
type Family struct {
	Item     Item
	Parent   Item
	Siblings []Item
}

// Acts answers nil where i is open at the process at.
func Acts(i Item, at string) error {
	switch {
	case i.State == StateDone:
		return ErrDone
	case i.State == StateWaiting:
		return ErrWaiting
	case i.Process != at:
		return ErrMoved
	}
	return nil
}

// HandOn answers the change that moves f.Item from its process to the
// one next, or splits it into a sub-item in each of several, the parent
// waiting. next names processes of from.Next only.
func HandOn(f Family, by string, from Process, next []string, now time.Time) (Change, error) {
	if err := Acts(f.Item, from.ID); err != nil {
		return Change{}, err
	}
	next = Once(next)
	if len(next) == 0 {
		return Change{}, ErrNotNext
	}
	for _, n := range next {
		if !slices.Contains(from.Next, n) {
			return Change{}, fmt.Errorf("%w: %q is not next after %q", ErrNotNext, n, from.Name)
		}
	}
	item := f.Item
	item.ChangedAt = now
	if len(next) == 1 {
		item.Process = next[0]
		return Change{
			Items: []Item{item},
			Moves: []Move{{ID: uuid.NewString(), Item: item.ID, From: from.ID, To: next, By: by, At: now}},
		}, nil
	}
	item.State = StateWaiting
	c := Change{Moves: []Move{{ID: uuid.NewString(), Item: item.ID, From: from.ID, To: next, By: by, At: now}}}
	for _, n := range next {
		sub := Item{
			ID: uuid.NewString(), Product: item.Product, Process: n, Parent: item.ID,
			Title: item.Title, Content: item.Content, State: StateOpen, SubItems: []string{}, ChangedAt: now,
		}
		item.SubItems = append(item.SubItems, sub.ID)
		c.Items = append(c.Items, sub)
		c.Moves = append(c.Moves, Move{ID: uuid.NewString(), Item: sub.ID, From: from.ID, To: []string{n}, By: by, At: now})
	}
	c.Items = append([]Item{item}, c.Items...)
	return c, nil
}

// Finish answers the change that makes f.Item done at the final process
// at. The last sub-item done is the one join: the parent opens again in
// its own process, handed on from this one.
func Finish(f Family, by string, at Process, now time.Time) (Change, error) {
	if err := Acts(f.Item, at.ID); err != nil {
		return Change{}, err
	}
	if len(at.Next) > 0 {
		return Change{}, ErrNotFinal
	}
	done := f.Item
	done.State, done.ChangedAt = StateDone, now
	c := Change{Items: []Item{done}}
	if f.Parent.ID == "" || f.Parent.State != StateWaiting || slices.ContainsFunc(f.Siblings, func(i Item) bool {
		return i.ID != done.ID && i.State != StateDone
	}) {
		return c, nil
	}
	parent := f.Parent
	parent.State, parent.ChangedAt = StateOpen, now
	c.Items = append(c.Items, parent)
	c.Moves = []Move{{ID: uuid.NewString(), Item: parent.ID, From: at.ID, To: []string{parent.Process}, By: by, At: now}}
	return c, nil
}

// First answers the process an order enters: the first, in the order
// the product keeps them, that no other names as next, else the first.
func First(processes []Process) (Process, bool) {
	if len(processes) == 0 {
		return Process{}, false
	}
	named := map[string]bool{}
	for _, p := range processes {
		for _, n := range p.Next {
			named[n] = true
		}
	}
	for _, p := range processes {
		if !named[p.ID] {
			return p, true
		}
	}
	return processes[0], true
}
