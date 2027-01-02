package mail

import (
	"context"
	netmail "net/mail"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrNotOwnFrom is answered where garam's From is on a domain that a
// company has connected.
var ErrNotOwnFrom = errorx.New(errorx.KindFailedPrecondition, "garam's From is on a domain that is a company's")

// KeepFrom answers next, which sends from from, refusing where that
// address is on a domain that companys says a company has: garam's own
// email never goes in a company's name (ADR-0476 decision 16). A From
// that is no address is an error.
func KeepFrom(next Sender, from string, companys func(ctx context.Context, domain string) (bool, error)) (Sender, error) {
	parsed, err := netmail.ParseAddress(from)
	if err != nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "garam's From is no email address")
	}
	_, domain, _ := strings.Cut(parsed.Address, "@")
	return ownFrom{next: next, domain: strings.ToLower(domain), companys: companys}, nil
}

type ownFrom struct {
	next     Sender
	domain   string
	companys func(context.Context, string) (bool, error)
}

// Send implements Sender.
func (o ownFrom) Send(ctx context.Context, m Message) error {
	theirs, err := o.companys(ctx, o.domain)
	if err != nil {
		return err
	}
	if theirs {
		return ErrNotOwnFrom
	}
	return o.next.Send(ctx, m)
}
