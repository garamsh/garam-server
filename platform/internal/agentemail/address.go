package agentemail

import (
	"regexp"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
)

// What the sealed columns hold.
const (
	ColumnAddress   = "email_addresses.name"
	ColumnDigestKey = "email_org_states.digest_key"
)

// Kind is what an address is.
type Kind string

// KindOwn is an address garam made for a bot.
const KindOwn Kind = "own"

// maxLocalName is the length of the longest name of an address.
const maxLocalName = 40

var localName = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)*$`)

// reserved receive what proves a domain to others, or speak for the mail
// system (ADR-0482 decision 6).
var reserved = []string{
	"postmaster", "abuse", "admin", "administrator", "webmaster",
	"hostmaster", "security", "noreply", "mailer-daemon",
}

// The 400 and 409 reasons of the address operations.
const (
	ReasonAddressReserved = "email.address_reserved"
	ReasonAddressUsed     = "email.address_used"
)

// Why an address cannot be had.
var (
	errAddressName     = errorx.New(errorx.KindInvalidArgument, "an address is 1 to 40 of a to z, 0 to 9, . and -, with no . at either end and no two together")
	ErrAddressReserved = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonAddressReserved}, "this name of an address is reserved")
	ErrAddressUsed = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonAddressUsed}, "this bot cannot have this address")
)

// LocalName answers whether name can be the part of an address before its
// domain.
func LocalName(name string) error {
	if len(name) > maxLocalName || !localName.MatchString(name) {
		return errAddressName
	}
	if slices.Contains(reserved, name) {
		return ErrAddressReserved
	}
	return nil
}
