package agentemail

import "github.com/garamsh/garam/lib/errorx"

// ReasonUnconfigured is the code of a refusal for want of a mail service.
const ReasonUnconfigured = "email_unconfigured"

// ErrUnconfigured refuses what needs a mail service a deployment has
// none of.
var ErrUnconfigured = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonUnconfigured}, "this garam has no email")
