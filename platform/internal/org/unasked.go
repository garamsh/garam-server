package org

import "slices"

// unasked is every action the manifests declare and no operation asks
// yet: the parts the actions they divide still cover (ADR-0473 decision
// 18). A rule naming one allows and blocks nothing by it, so no editor is
// offered one. The change that first asks one takes its name out.
var unasked = []string{
	"iam:connection.manage",
	"iam:email-domain.manage",
	"iam:email.read",
	"iam:email.send",
	"iam:group.grant",
	"iam:org.edit",
	"iam:org.invitation-manage",
	"iam:org.member-remove",
	"iam:org.member-role",
	"iam:org.member-suspend",
	"iam:plugin.manage",
	"iam:policy.link",
	"iam:project.grant",
	"iam:trust-policy.manage",
}

// IsUnasked reports whether a is declared and no operation asks it yet.
func IsUnasked(a string) bool {
	return slices.Contains(unasked, a)
}
