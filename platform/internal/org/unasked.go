package org

import "slices"

// unasked is every action the manifests declare and no operation asks
// yet (ADR-0473). A rule naming one allows and blocks nothing by it, so no editor is
// offered one. The change that first asks one takes its name out.
var unasked = []string{
	"iam:email-domain.manage",
	"iam:email.read",
	"iam:email.send",
}

// IsUnasked reports whether a is declared and no operation asks it yet.
func IsUnasked(a string) bool {
	return slices.Contains(unasked, a)
}
