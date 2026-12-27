package policyrelay

// PermissionDraft is a permit or a guardrail that is not stored, asked
// about beside what is.
type PermissionDraft struct {
	Kind Kind
	Text string
	// Policy is the GRN of the policy whose default version the text
	// would replace, empty for a new policy.
	Policy string
}

// PermissionTest asks what one subject is allowed on one resource.
type PermissionTest struct {
	Subject  Entity
	Resource Entity
	Actions  []string
	Context  map[string]string
	// Draft is nil where the stored policies alone are asked.
	Draft *PermissionDraft
}

// MaxTestActions is the most actions one test asks about.
const MaxTestActions = 20

// DecidingPolicy is a policy an answer rests on.
type DecidingPolicy struct {
	// ID is a policy of the organization's identifier, or a system
	// policy's.
	ID string
	// Name is empty for a system policy.
	Name string
}

// PermissionAnswer is what is decided of one action.
type PermissionAnswer struct {
	Action string
	// Needs are the context keys the action declares and the test left
	// out. With any, nothing is decided.
	Needs []string
	// Now is what is decided today, and Applied with the draft in
	// force, empty without one.
	Now     Tried
	Applied Tried
	// ForOwner is as in TrialResult, its Applied empty without a draft.
	ForOwner *TriedPair
	// Deciding is what Now rests on. It is nil where the writer may not
	// be told, and empty where no policy made the denial.
	Deciding *[]DecidingPolicy
}

// PermissionResult is what a test answers. With any problem there are
// no answers.
type PermissionResult struct {
	Problems []Problem
	Answers  []PermissionAnswer
}
