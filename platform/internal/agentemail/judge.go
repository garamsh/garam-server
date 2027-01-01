package agentemail

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// Answer is what a look learned of one record. No answer is kept apart
// from an answer without the record.
type Answer string

const (
	Present    Answer = "present"
	Absent     Answer = "absent"
	Unanswered Answer = "unanswered"
)

// Finding is what one look found.
type Finding struct {
	Value     Answer `json:"value"`
	Signing   Answer `json:"signing"`
	Receiving Answer `json:"receiving,omitempty"`
	// Rival is another organization's pending row whose value was
	// found, or zero.
	Rival uuid.UUID `json:"rival,omitzero"`
	// Seen says that the mail service sees its records.
	Seen bool `json:"seen"`
	// Service is what it said of them, or empty where it did not
	// answer.
	Service Sight `json:"service,omitempty"`
	// Stood is what was at the names of the records that were answered.
	Stood []Stood `json:"stood,omitempty"`
}

// Stood is what a look found at one record's name, of its type; none
// where there was nothing.
type Stood struct {
	Type   string   `json:"type"`
	Name   string   `json:"name"`
	Values []string `json:"values,omitempty"`
}

// How a record stood at a look.
const (
	LookRight  = "right"
	LookWrong  = "wrong"
	LookAbsent = "absent"
)

// Look answers how a record stood at the look, and what was there in its
// place; empty where the look got no answer for it.
func (f Finding) Look(r Record) (string, []string) {
	for _, s := range f.Stood {
		if s.Type != r.Type || s.Name != r.Name {
			continue
		}
		switch {
		case len(s.Values) == 0:
			return LookAbsent, nil
		case slices.Contains(s.Values, wanted(r)):
			return LookRight, nil
		}
		return LookWrong, s.Values
	}
	return "", nil
}

// The times of garam's ADR-0482 decision 3.
const (
	lookEvery      = time.Hour
	lookPending    = 5 * time.Minute
	lookAgain      = 10 * time.Minute
	pendingFirst   = 24 * time.Hour
	stopUnanswered = 24 * time.Hour
	endAfter       = 7 * 24 * time.Hour
)

// Judge answers what a domain becomes by what a look at now found, and
// the pending row that takes the name from it, or zero.
func Judge(d Domain, f Finding, now time.Time) (Domain, uuid.UUID) {
	if d.State == StateEnded {
		return d, uuid.Nil
	}
	d.LookedAt, d.Found = now, &f
	if d.State == StatePending {
		return judgePending(d, f, now), uuid.Nil
	}
	heir := uuid.Nil
	switch proof(f) {
	case Present:
		d = d.to(StateConnected, now)
		d.LostSince, d.GoneSince, d.UnansweredSince = time.Time{}, time.Time{}, time.Time{}
		d.Rival, d.RivalSince = uuid.Nil, time.Time{}
	case Absent:
		d.LostSince = since(d.LostSince, now)
		d.UnansweredSince = time.Time{}
		if f.Value == Absent && f.Rival != uuid.Nil {
			d, heir = judgeRival(d, f, now)
			break
		}
		d.Rival, d.RivalSince = uuid.Nil, time.Time{}
		switch {
		case d.State == StateConnected:
			d = d.to(StateDoubted, now)
			d.GoneSince = now
		case d.State == StateDoubted && now.Sub(d.GoneSince) >= lookAgain:
			d = d.to(StateStopped, now)
		}
	case Unanswered:
		d.LostSince = since(d.LostSince, now)
		d.UnansweredSince = since(d.UnansweredSince, now)
		if now.Sub(d.UnansweredSince) >= stopUnanswered {
			d = d.to(StateStopped, now)
		}
	}
	if d.State != StateEnded && !d.LostSince.IsZero() && now.Sub(d.LostSince) >= endAfter {
		d = d.to(StateEnded, now)
	}
	d.NextLookAt = now.Add(lookEvery)
	if d.State == StateDoubted || d.Rival != uuid.Nil {
		d.NextLookAt = now.Add(lookAgain)
	}
	return d, heir
}

// judgePending connects a row whose value is there and whose records
// the service sees, and ends one that has waited 7 days.
func judgePending(d Domain, f Finding, now time.Time) Domain {
	age := now.Sub(d.CreatedAt)
	switch {
	case age >= endAfter:
		return d.to(StateEnded, now)
	case f.Value == Present && f.Seen:
		d = d.to(StateConnected, now)
		d.NextLookAt = now.Add(lookEvery)
	case age < pendingFirst:
		d.NextLookAt = now.Add(lookPending)
	default:
		d.NextLookAt = now.Add(lookEvery)
	}
	return d
}

// judgeRival stops a domain whose value is gone while another
// organization's stands there, and ends it at a second such look 10
// minutes later at the earliest.
func judgeRival(d Domain, f Finding, now time.Time) (Domain, uuid.UUID) {
	if d.Rival != f.Rival {
		d.Rival, d.RivalSince = f.Rival, now
		return d.to(StateStopped, now), uuid.Nil
	}
	if now.Sub(d.RivalSince) < lookAgain {
		return d, uuid.Nil
	}
	d = d.to(StateEnded, now)
	if !f.Seen {
		return d, uuid.Nil
	}
	return d, f.Rival
}

// proof is the worse of what was found of the value and of the signing
// records, each of which a connected domain needs.
func proof(f Finding) Answer {
	switch {
	// A service that has given the name up signs nothing for it.
	case f.Value == Absent || f.Signing == Absent || f.Service == SightFailed:
		return Absent
	case f.Value == Unanswered || f.Signing == Unanswered:
		return Unanswered
	default:
		return Present
	}
}

// to is d in state s, with the time of the change where it is one.
func (d Domain) to(s State, at time.Time) Domain {
	if d.State != s {
		d.State = s
		d.Changes = append(d.Changes[:len(d.Changes):len(d.Changes)], Change{State: s, At: at})
	}
	return d
}

// since is first, or now where nothing came before.
func since(first, now time.Time) time.Time {
	if first.IsZero() {
		return now
	}
	return first
}

// EndsAt is when d ends unless its records are found, or zero where
// nothing ends it.
func (d Domain) EndsAt() time.Time {
	switch {
	case d.State == StatePending:
		return d.CreatedAt.Add(endAfter)
	case d.State != StateEnded && !d.LostSince.IsZero():
		return d.LostSince.Add(endAfter)
	}
	return time.Time{}
}

// Held says that d's records are right and another organization has its
// name, so that it stays pending.
func (d Domain) Held() bool {
	return d.State == StatePending && d.Found != nil && d.Found.Value == Present && d.Found.Seen
}
