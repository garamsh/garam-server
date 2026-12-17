package operator

import (
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ControllerProof is a positive proof, for one lifecycle decision by a
// hosted operator, that a controller of its organization currently
// holds the authority the decision needs (ADR-0078). It proves the
// state its reads found and is no transaction with the caller's
// store; the next decision asks again.
type ControllerProof struct {
	Controller grn.GRN
	Org        grn.GRN
	// Bot is the named bot's current placement on the controller,
	// nil where no bot was named.
	Bot *ProvenBot
}

// ProvenBot is a bot currently assigned to the proven controller,
// and that assignment's epoch, which is opaque.
type ProvenBot struct {
	Bot   grn.GRN
	Epoch string
}

// Controller proof sentinels.
var (
	// ErrControllerNotFound is one answer for a controller that is not
	// an operator of the caller's organization, so a caller learns
	// nothing about another organization's operators.
	ErrControllerNotFound = errorx.New(errorx.KindNotFound, "controller not found")
	// ErrControllerNotDelegated refuses a controller the caller's
	// current grant does not cover for iam:bot.activate.
	ErrControllerNotDelegated = errorx.New(errorx.KindPermissionDenied,
		"the delegation does not cover iam:bot.activate for this controller")
	// ErrBotNotFound is one answer for a bot that is not a bot
	// of the caller's organization or is assigned nowhere.
	ErrBotNotFound = errorx.New(errorx.KindNotFound, "bot not found")
	// ErrBotElsewhere refuses a bot assigned to another controller.
	ErrBotElsewhere = errorx.New(errorx.KindPermissionDenied, "the bot is not assigned to this controller")
)

// ParseController parses the controller a hosted operator names. One
// that is not an operator of audience's organization is
// ErrControllerNotFound, decided before anything is read about it.
func ParseController(audience grn.GRN, s string) (grn.GRN, error) {
	controller, err := grn.Parse(s)
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "controller", errorx.KindInvalidArgument)
	}
	if controller.ServiceType != ServiceType || controller.Organization != audience.Organization {
		return grn.GRN{}, ErrControllerNotFound
	}
	return controller, nil
}
