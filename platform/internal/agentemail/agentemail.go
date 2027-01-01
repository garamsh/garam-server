// Package agentemail is the email of an organization's bots (ADR-0476):
// the domains an organization connects, and whether each is still its.
package agentemail

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// State is where a connecting of a domain stands.
type State string

const (
	StatePending   State = "pending"
	StateConnected State = "connected"
	StateDoubted   State = "doubted"
	StateStopped   State = "stopped"
	StateEnded     State = "ended"
)

// Holds reports whether a row in this state has the name: no other
// organization's row may be connected while it does.
func (s State) Holds() bool {
	return s == StateConnected || s == StateDoubted || s == StateStopped
}

// Change is one change of a domain's state.
type Change struct {
	State State     `json:"state"`
	At    time.Time `json:"at"`
}

// Record is one DNS record a domain's owner writes.
type Record struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
	// Priority is an MX record's.
	Priority int `json:"priority,omitempty"`
}

// The types a Record has.
const (
	RecordTXT   = "TXT"
	RecordCNAME = "CNAME"
	RecordMX    = "MX"
)

// Records are what the mail service wants of a domain.
type Records struct {
	Signing   []Record `json:"signing"`
	Receiving []Record `json:"receiving"`
}

// Domain is one connecting of a name by an organization. A zero time
// says that what it names has not happened.
type Domain struct {
	ID       uuid.UUID
	Org      grn.GRN
	Name     string
	Proof    string
	Receives bool
	Records  Records
	State    State
	Changes  []Change
	// Found is what the last look found, or nil before the first.
	Found      *Finding
	CreatedAt  time.Time
	NextLookAt time.Time
	LookedAt   time.Time
	PressedAt  time.Time
	// LostSince is the first look of those that have since failed.
	LostSince time.Time
	// GoneSince is the answer without the records that made it doubted.
	GoneSince       time.Time
	UnansweredSince time.Time
	// Rival is another organization's pending row whose value stood
	// where this one's was gone, first at RivalSince.
	Rival      uuid.UUID
	RivalSince time.Time
	// RenewalOwed says that the name was to be made again at the
	// service and has no new records yet.
	RenewalOwed bool
}

// ProofRecord is garam's own record, which proves the domain.
func (d Domain) ProofRecord() Record {
	return Record{Type: RecordTXT, Name: proofLabel + d.Name, Value: proofPrefix + d.Proof}
}

const (
	proofLabel  = "_garam."
	proofPrefix = "garam-domain="
)

// The limits of ADR-0476 decision 2 on an organization's rows.
const (
	MaxLivePerOrg    = 5
	MaxPendingPerOrg = 3
	// MaxConnectsHourly is how many connectings an organization, and a
	// person over their organizations, begins in an hour, the refused
	// ones too, each of which asks the mail service and the DNS.
	MaxConnectsHourly = 20
	// MaxConnectsHourlyAll is that of the whole deployment.
	MaxConnectsHourlyAll = 200
	// MaxPendingPerPerson is how many pending rows a person has made
	// over their organizations.
	MaxPendingPerPerson = 6
)

// The 400, 404, 409 and 429 reasons of the domain operations.
const (
	ReasonName           = "email.domain_name"
	ReasonInUse          = "email.domain_in_use"
	ReasonLimit          = "email.domain_limit"
	ReasonState          = "email.domain_state"
	ReasonLookedRecently = "email.looked_recently"
)

var (
	ErrName = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonName}, "this is not a domain that can be connected")
	ErrInUse = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonInUse}, "email for this name goes to another service")
	ErrLimit = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonLimit}, "no more domains can be connected now")
	ErrState = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonState}, "this domain's connection has ended")
	// ErrConnecting refuses a second row of a name the organization
	// still has.
	ErrConnecting = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonState}, "the organization has this domain already")
	ErrLookedRecently = errorx.NewWithReason(errorx.KindResourceExhausted,
		errorx.Reason{Code: ReasonLookedRecently}, "this domain was looked at within the last minute")
	ErrNotFound = errorx.New(errorx.KindNotFound, "no such email domain")
)

// ascii is a domain name in lower case and in its ASCII form.
func ascii(given string) (string, error) {
	name, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.TrimSpace(given), "."))
	return strings.ToLower(name), err
}

// Name answers a domain name in lower case and in its ASCII form, or
// ErrName. It has two labels at least, is no suffix under which anybody
// registers, and is not own, the domain garam sends its email from.
func Name(given, own string) (string, error) {
	name, err := ascii(given)
	if err != nil {
		return "", ErrName
	}
	labels := strings.Split(name, ".")
	suffix, _ := publicsuffix.PublicSuffix(name)
	ours, err := ascii(own)
	if err != nil {
		ours = strings.ToLower(own)
	}
	if len(labels) < 2 || len(proofLabel)+len(name) > 253 || name == ours || name == suffix {
		return "", ErrName
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || strings.Trim(l, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" ||
			strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return "", ErrName
		}
	}
	// An address written as numbers is not a name.
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return "", ErrName
	}
	return name, nil
}
