package keyfile

// Projected and OwnerOnly expose the two rules to the external test
// package, for an owner an unprivileged test cannot give a file.
var (
	Projected = projected
	OwnerOnly = ownerOnly
)
