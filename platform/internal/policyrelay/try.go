package policyrelay

// Trial is a permit or a guardrail that is not stored, and the one
// question it is tried with (ADR-0430).
type Trial struct {
	Kind Kind
	Text string
	// Policy is the GRN of the policy whose default version Text would
	// replace, and empty for a new policy.
	Policy   string
	Subject  Entity
	Action   string
	Resource Entity
	// Context is the values of the action's context.
	Context map[string]string
}

// Tried is one decision of a trial.
type Tried string

const (
	// TriedAllow is an allow.
	TriedAllow Tried = "allow"
	// TriedDeny is a denial.
	TriedDeny Tried = "deny"
	// TriedUnknown is a decision that met a condition it could not
	// evaluate.
	TriedUnknown Tried = "unknown"
)

// TrialResult is what the service answers a trial. With problems or
// needs it decides nothing.
type TrialResult struct {
	Problems []Problem
	// Needs are the context keys the action declares and the trial left
	// out.
	Needs []string
	// Now is what is decided today, and Applied what would be with the
	// text in force.
	Now     Tried
	Applied Tried
	// ForOwner is what is decided for a bot acting for the user who owns
	// it, where that differs from Now and Applied, and nil otherwise.
	ForOwner *TriedPair
}

// TriedPair is what is decided today and with the text in force.
type TriedPair struct {
	Now     Tried
	Applied Tried
}

// AuditTrial is who tried and what was decided, on a trial's record.
type AuditTrial struct {
	// By is the GRN of who asked.
	By      string
	Now     Tried
	Applied Tried
}
