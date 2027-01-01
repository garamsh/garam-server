//go:build policyservice

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"testing"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/require"
)

// did is one request as cookie that has to answer want, and what it
// changed is told to the service before the next.
func (s *relayStack) did(t *testing.T, want int, as *http.Cookie, method, path, body string) string {
	t.Helper()
	status, got := browse(t, method, s.origin+path, as, body)
	require.Equal(t, want, status, "%s %s %s: %s", method, path, body, got)
	s.rp.deliver(t)
	return got
}

// wrote makes a policy as cookie and answers its path.
func (s *relayStack) wrote(t *testing.T, as *http.Cookie, body string) string {
	t.Helper()
	status, got := s.create(t, as, body)
	require.Equal(t, http.StatusCreated, status, "%s: %s", body, got)
	return "/iam-policies/" + policyID(t, got)
}

func roleLink(role, principal, resource string) string {
	raw, _ := json.Marshal(map[string]any{"kind": "role-link", "roleLink": map[string]string{
		"role": role, "scope": "organization", "principal": principal, "resource": resource,
	}})
	return string(raw)
}

// guardrails is one on everybody, one on all people and one on a team
// that whoever writes it is not in.
func guardrails(team string) map[string]string {
	return map[string]string{
		"everybody":  `forbid (principal, action == Iam::Action::"org.delete", resource);`,
		"all people": `forbid (principal is Iam::User, action == Iam::Action::"org.delete", resource);`,
		"a team they are not in": fmt.Sprintf(
			`forbid (principal in Iam::Team::%q, action == Iam::Action::"org.read", resource);`, team),
	}
}

// manages is what an administrator does by hand with members, invitations,
// a team's role, role links and guardrails, done and taken back as as.
func (s *relayStack) manages(t *testing.T, as *http.Cookie, who grn.GRN) {
	t.Helper()
	bob := "grn:root/iam/user/bob"
	member := "/members/" + url.PathEscape(bob)

	s.did(t, http.StatusOK, as, http.MethodPatch, member, `{"role":"admin"}`)
	s.did(t, http.StatusOK, as, http.MethodPatch, member, `{"role":"member"}`)

	s.did(t, http.StatusCreated, as, http.MethodPost, "/invitations", `{"role":"admin"}`)
	var pending apigen.PendingInvitationPage
	require.NoError(t, json.Unmarshal([]byte(s.did(t, http.StatusOK, as, http.MethodGet, "/invitations", "")), &pending))
	require.Len(t, pending.Invitations, 1)
	s.did(t, http.StatusNoContent, as, http.MethodDelete, "/invitations/"+url.PathEscape(fmt.Sprint(pending.Invitations[0].Id)), "")

	members, team := s.made(t, "groups", "leads")
	given := s.wrote(t, as, roleLink("admin", team, s.acme.String()))
	s.did(t, http.StatusNoContent, as, http.MethodPost, members, fmt.Sprintf(`{"memberGrn":%q}`, bob))
	s.did(t, http.StatusNoContent, as, http.MethodDelete, members+"/"+url.PathEscape(bob), "")
	s.did(t, http.StatusNoContent, as, http.MethodDelete, given, "")
	s.did(t, http.StatusNoContent, as, http.MethodDelete, path.Dir(members), "")

	_, apart := s.made(t, "groups", "apart")
	// A person's role in the organization is their membership's, so the
	// links written by hand are a team's.
	for _, role := range []string{"member", "admin"} {
		link := s.wrote(t, as, roleLink(role, apart, s.acme.String()))
		s.did(t, http.StatusNoContent, as, http.MethodDelete, link, "")
	}
	// A worker's link is a bot's. The relay sends none, so the service is
	// asked directly as who.
	writer := &policyv1.Subject{Type: "Iam::User", Id: who.String()}
	worker := grn.New("acme", "policy", "worker-by-hand").String()
	_, err := s.rp.client.CreatePolicy(t.Context(), &policyv1.CreatePolicyRequest{
		Writer: writer, Org: s.acme.String(), Policy: worker, Name: "worker",
		Body: &policyv1.PolicyBody{Body: &policyv1.PolicyBody_RoleLink{RoleLink: &policyv1.RoleLink{
			Role: policyv1.Role_ROLE_WORKER, Scope: policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION,
			Principal: &policyv1.EntityRef{Type: "Iam::Bot", Id: "grn:acme/iam/bot/0123456789abcdef"},
			Resource:  &policyv1.EntityRef{Type: "Iam::Org", Id: s.acme.String()},
		}}},
	})
	require.NoError(t, err)
	_, err = s.rp.client.DeletePolicy(t.Context(), &policyv1.DeletePolicyRequest{
		Writer: writer, Org: s.acme.String(), Policy: worker,
	})
	require.NoError(t, err)

	for on, text := range guardrails(apart) {
		t.Run(on, func(t *testing.T) {
			rule := s.wrote(t, as, textBody("guardrail", text))
			s.did(t, http.StatusNoContent, as, http.MethodPost, rule+"/activate", "")
			s.did(t, http.StatusCreated, as, http.MethodPost, rule+"/versions",
				fmt.Sprintf(`{"body":%s}`, textBody("guardrail", text+" // edited")))
			s.did(t, http.StatusNoContent, as, http.MethodPost, rule+"/activate", "")
			s.did(t, http.StatusNoContent, as, http.MethodPost, rule+"/deactivate", "")
			s.did(t, http.StatusNoContent, as, http.MethodDelete, rule, "")
		})
	}
}

// ADR-0473, when 5 is done: what an administrator, an owner and a member
// who was permitted inviting do by hand today still is done.
func TestManagingByHand_WhatWorksTodayStillDoes(t *testing.T) {
	t.Run("an administrator", func(t *testing.T) {
		s := newRelayStack(t, realRelay)
		s.manages(t, s.admin, s.adminGRN)
	})

	t.Run("an owner", func(t *testing.T) {
		s := newRelayStack(t, realRelay)
		s.manages(t, s.owner, s.ownerGRN)

		naming := s.wrote(t, s.owner, textBody("guardrail", fmt.Sprintf(
			`forbid (principal == Iam::User::%q, action == Iam::Action::"org.read", resource);`, s.ownerGRN)))
		s.did(t, http.StatusNoContent, s.owner, http.MethodPost, naming+"/activate", "")
		s.did(t, http.StatusNoContent, s.owner, http.MethodDelete, naming, "")

		s.did(t, http.StatusOK, s.owner, http.MethodPatch,
			"/members/"+url.PathEscape(s.adminGRN.String()), fmt.Sprintf(`{"role":%q}`, org.RoleOwner))
		// The service outlives the test, so the role is given back.
		s.did(t, http.StatusOK, s.owner, http.MethodPatch,
			"/members/"+url.PathEscape(s.adminGRN.String()), fmt.Sprintf(`{"role":%q}`, org.RoleAdmin))
	})

	t.Run("a member permitted inviting alone", func(t *testing.T) {
		s := newRelayStack(t, realRelay)
		bob := "grn:root/iam/user/bob"
		s.did(t, http.StatusForbidden, s.other, http.MethodPost, "/invitations", `{"role":"member"}`)
		permit := s.wrote(t, s.owner, textBody("permit", fmt.Sprintf(
			`permit (principal == Iam::User::%q, action == Iam::Action::"org.invite", resource in Iam::Org::%q);`,
			bob, s.acme)))
		s.did(t, http.StatusNoContent, s.owner, http.MethodPost, permit+"/activate", "")
		s.did(t, http.StatusCreated, s.other, http.MethodPost, "/invitations", `{"role":"member"}`)
	})
}
