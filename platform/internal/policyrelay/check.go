package policyrelay

// Draft is a permit or a guardrail to check: its text, or the choices
// to write it from. Exactly one is set.
type Draft struct {
	Text    *string
	Choices *Choices
}

// Choices is what a policy says as who, what, where and when. The
// policy service alone reads and writes them (ADR-0427).
type Choices struct {
	Who     []Target
	Actions []string
	Where   []Target
	When    []Condition
}

// Entity is one entity as the policy names it.
type Entity struct {
	Type string
	ID   string
}

// Target is one item of who or of where: Entity alone, Within alone,
// Kind alone, or Kind with Within.
type Target struct {
	Entity *Entity
	Within *Entity
	Kind   string
}

// Condition holds where the context's Key equals Value.
type Condition struct {
	Key   string
	Value string
}

// Problem is one thing a save would refuse. Line and Column are counted
// from 1, and 0 where the problem is about no one place.
type Problem struct {
	Message string
	Line    int32
	Column  int32
}

// Report is what the service answers a check. With problems it carries
// neither choices nor text.
type Report struct {
	Problems []Problem
	// Choices is set only where the text says exactly what they say.
	Choices *Choices
	Text    string
}
