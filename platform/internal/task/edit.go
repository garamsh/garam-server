package task

import (
	"slices"
	"strings"

	rules "github.com/garamsh/garam/lib/task"
)

// Edit is a change of a task's words or of who answers for it. A nil
// field stays.
type Edit struct {
	// Version is the task's as the caller read it.
	Version     int64
	Title       *string
	Text        *string
	Due         *string
	Accountable *string
}

// worded are the parts whose writing refuses another of them that names
// an earlier version (ADR-0470).
var worded = []string{PartTitle, PartText, PartDue, PartLinks}

// unchangedSince refuses where since, the parts written after the
// version a write names, holds one of parts.
func unchangedSince(since, parts []string) error {
	if slices.ContainsFunc(since, func(p string) bool { return slices.Contains(parts, p) }) {
		return rules.ErrChanged
	}
	return nil
}

// writable refuses who may not write the task's words, links and
// readers.
func (s State) writable(by Actor) error {
	if s.Unreadable {
		return errUnreadable
	}
	if !s.Head.Writes(by.ID) {
		return rules.ErrParty
	}
	return nil
}

// CheckEdit refuses who may not make e, before anybody it names is
// looked up. Who is accountable is changed by whoever asked for the task
// or is accountable now, and nobody else: either may delete it, so one
// who could name themselves could delete what they may not.
func (s State) CheckEdit(by Actor, e Edit) error {
	if err := s.writable(by); err != nil {
		return err
	}
	if e.Accountable != nil && *e.Accountable != s.Head.Accountable && !s.Head.Deletes(by.ID) {
		return rules.ErrParty
	}
	return nil
}

// Edit is what by makes of the task by e. accountable is who
// e.Accountable names, nil where it names nobody, and since are the
// parts written after e.Version.
func (s State) Edit(by Actor, e Edit, accountable *Party, since []string) (Change, error) {
	if err := s.CheckEdit(by, e); err != nil {
		return Change{}, err
	}
	if err := unchangedSince(since, worded); err != nil {
		return Change{}, err
	}
	out := Change{Head: s.Head}
	set := func(part string, to *string, from *string, check func(string) error) error {
		if to == nil || *to == *from {
			return nil
		}
		if err := check(*to); err != nil {
			return err
		}
		*from, out.Parts = *to, append(out.Parts, part)
		return nil
	}
	if err := set(PartTitle, e.Title, &out.Head.Title, rules.CheckTitle); err != nil {
		return Change{}, err
	}
	text := s.Text
	if err := set(PartText, e.Text, &text, rules.CheckText); err != nil {
		return Change{}, err
	}
	if text != s.Text {
		out.Text = &text
	}
	if err := set(PartDue, e.Due, &out.Head.Due, rules.CheckDue); err != nil {
		return Change{}, err
	}
	if e.Accountable == nil {
		return out, nil
	}
	to := ""
	if accountable != nil {
		to = accountable.ID
	}
	if to == out.Head.Accountable {
		return out, nil
	}
	if to != "" {
		if err := by.MayBring(to, s.People); err != nil {
			return Change{}, err
		}
	}
	out.Head.Accountable, out.Parts = to, append(out.Parts, PartAccountable)
	if by.Bot && !s.keepsPerson(out.Head.Task, accountable) {
		return Change{}, ErrNoPerson
	}
	if err := by.admit(s.People, to); err != nil {
		return Change{}, err
	}
	return out, nil
}

// CheckConfirm refuses who may not confirm the task at version.
func (s State) CheckConfirm(by Actor, version int64) error {
	switch {
	case s.Unreadable:
		return errUnreadable
	case by.Bot || !s.Head.Writes(by.ID):
		return rules.ErrParty
	case version != s.Version:
		return rules.ErrChanged
	}
	return nil
}

// MayDelete refuses who may not delete the task. asker is whoever asked
// for it as far as that shows without opening it, empty where it does
// not. A task that does not open names nobody else, so it is deleted by
// its asker alone, and another is answered that it does not open.
func (s State) MayDelete(by Actor, asker string) error {
	if s.Unreadable {
		if by.ID != asker {
			return errUnreadable
		}
		return nil
	}
	if !s.Head.Deletes(by.ID) {
		return rules.ErrParty
	}
	return nil
}

func checkLinks(links []Link) error {
	sent := make([]string, len(links))
	for i, l := range links {
		if l.Service == "" || l.Target == "" || strings.Contains(l.Target, "#") {
			return rules.ErrLinks
		}
		sent[i] = l.String()
	}
	return rules.CheckLinks(sent)
}

// Link is what by's adding link does. One the task has does nothing.
func (s State) Link(by Actor, link Link, since []string) (Change, error) {
	if err := s.writable(by); err != nil {
		return Change{}, err
	}
	if slices.ContainsFunc(s.Links, link.same) {
		return Change{Head: s.Head}, nil
	}
	if err := unchangedSince(since, worded); err != nil {
		return Change{}, err
	}
	if err := checkLinks(append(slices.Clone(s.Links), link)); err != nil {
		return Change{}, err
	}
	return Change{Head: s.Head, Parts: []string{PartLinks}}, nil
}

// Unlink is what by's taking link off does. One the task does not have
// does nothing.
func (s State) Unlink(by Actor, link Link, since []string) (Change, error) {
	if err := s.writable(by); err != nil {
		return Change{}, err
	}
	if !slices.ContainsFunc(s.Links, link.same) {
		return Change{Head: s.Head}, nil
	}
	if err := unchangedSince(since, worded); err != nil {
		return Change{}, err
	}
	return Change{Head: s.Head, Parts: []string{PartLinks}}, nil
}

// SetReaders is what by's putting readers in the place of the added
// readers does.
func (s State) SetReaders(by Actor, readers []string, since []string) (Change, error) {
	if err := s.writable(by); err != nil {
		return Change{}, err
	}
	if err := unchangedSince(since, []string{PartReaders}); err != nil {
		return Change{}, err
	}
	if err := rules.CheckReaders(readers); err != nil {
		return Change{}, err
	}
	for _, r := range readers {
		if !slices.Contains(s.Readers, r) {
			if err := by.MayBring(r, s.People); err != nil {
				return Change{}, err
			}
		}
	}
	out := Change{Head: s.Head}
	added := slices.ContainsFunc(readers, func(r string) bool { return !slices.Contains(s.Readers, r) })
	if added || len(readers) != len(s.Readers) {
		out.Parts = []string{PartReaders}
	}
	if err := by.admit(s.People, readers...); err != nil {
		return Change{}, err
	}
	return out, nil
}

// CheckRehelp refuses who may not make helpers the task's helpers, before
// anybody it names is looked up.
func (s State) CheckRehelp(by Actor, helpers []string, since []string) error {
	if s.Unreadable {
		return errUnreadable
	}
	if _, err := s.Head.Rehelp(by.ID, helpers); err != nil {
		return err
	}
	return unchangedSince(since, []string{PartHelpers})
}

// SetHelpers is what by makes of the task by naming who helps with it.
// helpers are who was named, added those among them who did not help
// before, and since the parts written after the version the write names.
// The move it answers is none: who joins and leaves is kept one move
// each, from Joined and Left.
func (s State) SetHelpers(by Actor, helpers []string, added []Party, since []string) (Change, error) {
	if err := s.CheckRehelp(by, helpers, since); err != nil {
		return Change{}, err
	}
	now, err := s.Head.Rehelp(by.ID, helpers)
	if err != nil {
		return Change{}, err
	}
	was := s.Head.Task
	out := Change{Head: s.Head}
	out.Head.Task = now
	in := make([]string, 0, len(added))
	for _, h := range added {
		if err := by.MayBring(h.ID, s.People); err != nil {
			return Change{}, err
		}
		in = append(in, h.ID)
	}
	left := Left(was, now)
	if len(in) == 0 && len(left) == 0 {
		return out, nil
	}
	out.Parts = []string{PartHelpers}
	if by.Bot && len(left) > 0 && !s.keepsAnyPerson(now, added) {
		return Change{}, ErrNoPerson
	}
	out.withdraw(was, s.Questions)
	if err := by.admit(s.People, in...); err != nil {
		return Change{}, err
	}
	return out, nil
}

// Joined are the helpers of now who were none of was.
func Joined(was, now rules.Task) []string {
	return slices.DeleteFunc(slices.Clone(now.Helpers), was.Helps)
}

// Left are the helpers of was who are none of now.
func Left(was, now rules.Task) []string {
	return slices.DeleteFunc(slices.Clone(was.Helpers), now.Helps)
}

// keepsAnyPerson is keepsPerson for a change that brings in added.
func (s State) keepsAnyPerson(now rules.Task, added []Party) bool {
	if s.keepsPerson(now, nil) {
		return true
	}
	return slices.ContainsFunc(added, Party.person)
}
