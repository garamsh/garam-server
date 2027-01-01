package org

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// DeletionLasts is how long a deletion that began keeps people from
// joining and apps from being installed. One that did not finish holds
// nothing back after it, and the same request begins it again.
const DeletionLasts = 10 * time.Minute

// Erasing is an organization being erased, who asked for it and when it
// began.
type Erasing struct {
	Org, By grn.GRN
	Since   time.Time
}

// ErrServicesBusy is a deletion that waits for a service to say it erased
// the organization. It goes on without being asked again.
var ErrServicesBusy = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.services_busy",
	"a service is still erasing the organization; the deletion goes on", nil)

// Refusals of a deletion (ADR-0422).
var (
	// ErrOrgChanged refuses to delete more than the owner was shown.
	ErrOrgChanged = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.changed",
		"the organization's members, the organizations its apps are installed in or the clusters that cannot be reached changed; read what the deletion takes again", nil)
	// ErrConfirmation refuses a confirmation no preview answered.
	ErrConfirmation = errorx.New(errorx.KindInvalidArgument, "the confirmation is not one a deletion preview answered")
)

// InstalledApp is an app of an Organization in another that installed it.
type InstalledApp struct {
	App          grn.GRN
	Name         string
	Organization grn.GRN
	// Bots is how many bots Organization runs through it. They stay on
	// its clusters.
	Bots int
}

// Reach is whom deleting an Organization concerns beyond what it holds:
// its members, and the organizations that installed its apps.
type Reach struct {
	Members   []grn.GRN
	Installed []InstalledApp
}

// Confirmation is what an owner was shown before they delete: a digest
// of the Reach, and the places that could not be told to take their bots
// away. It holds nothing the preview does not say, and is not secret.
type Confirmation struct {
	members, installed digest
	silent             []placeTag
}

type (
	digest   [16]byte
	placeTag [6]byte
)

// confirmationVersion is the first byte of an encoded Confirmation.
const confirmationVersion = 1

// Confirm is the Confirmation of reach with the places silent.
func Confirm(reach Reach, silent []grn.GRN) Confirmation {
	members, installed := make([]string, 0, len(reach.Members)), make([]string, 0, len(reach.Installed))
	for _, m := range reach.Members {
		members = append(members, m.String())
	}
	for _, i := range reach.Installed {
		installed = append(installed, i.App.String()+" "+i.Organization.String())
	}
	c := Confirmation{members: digestOf(members), installed: digestOf(installed)}
	for _, p := range silent {
		c.silent = append(c.silent, tagOf(p))
	}
	slices.SortFunc(c.silent, func(a, b placeTag) int { return bytes.Compare(a[:], b[:]) })
	return c
}

// digestOf is the same for the same set, whatever its order.
func digestOf(names []string) digest {
	slices.Sort(names)
	h := sha256.New()
	for _, n := range names {
		h.Write([]byte(n))
		h.Write([]byte{0})
	}
	return digest(h.Sum(nil)[:len(digest{})])
}

func tagOf(place grn.GRN) placeTag {
	sum := sha256.Sum256([]byte(place.String()))
	return placeTag(sum[:len(placeTag{})])
}

// ParseConfirmation reads one String wrote, or answers ErrConfirmation.
func ParseConfirmation(s string) (Confirmation, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	head := 1 + 2*len(digest{})
	if err != nil || len(raw) < head || raw[0] != confirmationVersion || (len(raw)-head)%len(placeTag{}) != 0 {
		return Confirmation{}, ErrConfirmation
	}
	c := Confirmation{members: digest(raw[1:17]), installed: digest(raw[17:head])}
	for tag := range slices.Chunk(raw[head:], len(placeTag{})) {
		c.silent = append(c.silent, placeTag(tag))
	}
	return c, nil
}

// String is c as a caller hands it back.
func (c Confirmation) String() string {
	raw := append([]byte{confirmationVersion}, c.members[:]...)
	raw = append(raw, c.installed[:]...)
	for _, tag := range c.silent {
		raw = append(raw, tag[:]...)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// Check answers ErrOrgChanged where reach is not what c was made of.
func (c Confirmation) Check(reach Reach) error {
	now := Confirm(reach, nil)
	if now.members != c.members || now.installed != c.installed {
		return ErrOrgChanged
	}
	return nil
}

// Leaves reports whether c's owner was shown that place cannot be told,
// so that what it runs stays there.
func (c Confirmation) Leaves(place grn.GRN) bool { return slices.Contains(c.silent, tagOf(place)) }
