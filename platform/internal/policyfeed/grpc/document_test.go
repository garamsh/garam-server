package grpc

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// TestSendDocumentAccess_TheRestrictionIsTheForbidTheDecisionsRead pins
// the forbid of a page shared only to those listed to the text the policy
// service's own cases decide with
// (policy/crates/decision/tests/document_access.rs, `narrowed`): a role
// or an action added to one side alone fails here.
func TestSendDocumentAccess_TheRestrictionIsTheForbidTheDecisionsRead(t *testing.T) {
	const page = "grn:acme/iam/document/secret"
	assert.Equal(t, `forbid (principal, action, resource in Iam::Document::"grn:acme/iam/document/secret")
  unless { (resource has author && principal == resource.author && !(action in [Iam::Action::"document.manage"]) && !(context has reach))
    || (principal in Iam::Listing::"grn:acme/iam/listing/secret-view" && !(action in [Iam::Action::"document.comment", Iam::Action::"document.write", Iam::Action::"document.manage"]))
    || (principal in Iam::Listing::"grn:acme/iam/listing/secret-comment" && !(action in [Iam::Action::"document.write", Iam::Action::"document.manage"]))
    || (principal in Iam::Listing::"grn:acme/iam/listing/secret-edit" && !(action in [Iam::Action::"document.manage"]))
    || principal in Iam::Listing::"grn:acme/iam/listing/secret-manage"
    || (resource == Iam::Document::"grn:acme/iam/document/secret" && !(context has reach) && ((principal in Iam::Listing::"grn:acme/iam/listing/secret-page-view" && !(action in [Iam::Action::"document.comment", Iam::Action::"document.write", Iam::Action::"document.manage"])) || (principal in Iam::Listing::"grn:acme/iam/listing/secret-page-comment" && !(action in [Iam::Action::"document.write", Iam::Action::"document.manage"])) || (principal in Iam::Listing::"grn:acme/iam/listing/secret-page-edit" && !(action in [Iam::Action::"document.manage"])))) };`,
		listedForbid(grn.New("acme", "document", "secret"), page))
}

// TestAuthorPermit_IsThePermitTheDecisionsRead pins the permit of who
// wrote a page to the text of the same cases (`authors`).
func TestAuthorPermit_IsThePermitTheDecisionsRead(t *testing.T) {
	assert.Equal(t, `permit (principal is Iam::User in Iam::OrgMembers::"grn:root/iam/org/acme", action in [Iam::Action::"document.read", Iam::Action::"document.comment", Iam::Action::"document.write"], resource is Iam::Document in Iam::Org::"grn:root/iam/org/acme")
  when { resource has author && principal == resource.author }
  unless { context has reach };`, authorPermit("grn:root/iam/org/acme"))
}

// TestListedForbid_EachRolesActionsAreAPrefixOfManages holds what the
// forbid is written from: a role carries the actions of the one below it
// and more, in one order, so what it does not carry is the rest of
// manage's.
func TestListedForbid_EachRolesActionsAreAPrefixOfManages(t *testing.T) {
	all := cowork.RoleManage.Actions()
	for _, role := range cowork.Roles {
		assert.Equal(t, all[:len(role.Actions())], role.Actions(), role)
	}
}
