package api

import (
	"fmt"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// maxPermissionChecks bounds one request, so a page asking what it
// offers costs the policy service a page's worth of checks and no more.
const maxPermissionChecks = 50

// onOrg is the kind of a pair that names no resource: the org itself.
const onOrg apigen.PermissionResourceType = ""

const (
	kindGroup   = apigen.PermissionResourceTypeGroup
	kindProject = apigen.PermissionResourceTypeProject
	kindBot     = apigen.PermissionResourceTypeBot
	kindPolicy  = apigen.PermissionResourceTypePolicy
	// kindInstallation is an app installed in the organization, which
	// its own routes and its instances' are decided on (ADR-0192).
	kindInstallation = apigen.PermissionResourceTypeInstallation
	// kindInstance is one of an installation's instances, which a
	// declaration is placed on (ADR-0192 decision 10).
	kindInstance = apigen.PermissionResourceTypeInstance
)

// decidedBy is what enforcement reads to decide an action.
type decidedBy int

const (
	// decidedByCheck is the policy service's Check alone, which this operation
	// asks too.
	decidedByCheck decidedBy = iota
	// decidedByGrant is the check a mint of the action runs, which this
	// operation asks too, and a delegation grant to the operator
	// (ADR-0078), which it does not read.
	decidedByGrant
	// decidedByDelegation is the check every write of a delegation runs,
	// on current policy past the policy service's cache, which this operation
	// asks too.
	decidedByDelegation
)

// actionRule is how enforcement checks one action: the kinds of
// resource its operations address, and what decides it.
type actionRule struct {
	on        []apigen.PermissionResourceType
	decidedBy decidedBy
	// checkedOnOrg says the pair on the organization is decided by
	// Check alone, whatever decidedBy says of the pairs on resources:
	// an operation on the organization enforces the action by itself.
	checkedOnOrg bool
	// withoutPermits asks the service as a write of the action decides
	// it, leaving the organization's permits out (ADR-0175).
	withoutPermits bool
}

// actionRules holds one rule per action org.Actions defines, read off
// the operations that enforce it. An action with no rule
// pairs with nothing, so every pair naming it is refused.
var actionRules = map[string]actionRule{
	org.ActionOrgRead:   {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgUpdate: {on: []apigen.PermissionResourceType{onOrg}},
	// What is the owner's is asked with the permits left out (ADR-0473
	// decision 3).
	org.ActionOrgDelete:     {on: []apigen.PermissionResourceType{onOrg}, withoutPermits: true},
	org.ActionOrgMemberList: {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgInvite:     {on: []apigen.PermissionResourceType{onOrg}},

	// The parts of the divided actions (ADR-0473 decision 18). A pair
	// naming a divided one is answered by its parts (partsAsked).
	org.ActionOrgEdit:             {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgInvitationManage: {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgMemberRole:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgMemberSuspend:    {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgMemberRemove:     {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionConnectionManage:    {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionTrustPolicyManage:   {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionPluginManage:        {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionPolicyLink:          {on: []apigen.PermissionResourceType{onOrg, kindPolicy}},
	org.ActionGroupGrant:          {on: []apigen.PermissionResourceType{onOrg, kindGroup}},
	org.ActionProjectGrant:        {on: []apigen.PermissionResourceType{onOrg, kindProject}},

	org.ActionGroupCreate:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionGroupRead:         {on: []apigen.PermissionResourceType{onOrg, kindGroup}},
	org.ActionGroupUpdate:       {on: []apigen.PermissionResourceType{kindGroup}},
	org.ActionGroupDelete:       {on: []apigen.PermissionResourceType{kindGroup}},
	org.ActionGroupMemberList:   {on: []apigen.PermissionResourceType{kindGroup}},
	org.ActionGroupMemberAdd:    {on: []apigen.PermissionResourceType{kindGroup}},
	org.ActionGroupMemberRemove: {on: []apigen.PermissionResourceType{kindGroup}},

	org.ActionProjectCreate:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionProjectRead:         {on: []apigen.PermissionResourceType{onOrg, kindProject}},
	org.ActionProjectUpdate:       {on: []apigen.PermissionResourceType{kindProject}},
	org.ActionProjectDelete:       {on: []apigen.PermissionResourceType{kindProject}},
	org.ActionProjectMemberList:   {on: []apigen.PermissionResourceType{kindProject}},
	org.ActionProjectMemberAdd:    {on: []apigen.PermissionResourceType{kindProject}},
	org.ActionProjectMemberRemove: {on: []apigen.PermissionResourceType{kindProject}},

	org.ActionPolicyCreate: {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionPolicyRead:   {on: []apigen.PermissionResourceType{onOrg, kindPolicy}},
	// A policy write is decided on the organization (ADR-0172), so a
	// policy not yet written can be asked about there.
	org.ActionPolicyUpdate: {on: []apigen.PermissionResourceType{onOrg, kindPolicy}},
	org.ActionPolicyAttach: {on: []apigen.PermissionResourceType{onOrg, kindPolicy}},
	org.ActionPolicyDetach: {on: []apigen.PermissionResourceType{onOrg, kindPolicy}},
	org.ActionPolicyDelete: {on: []apigen.PermissionResourceType{onOrg, kindPolicy}},
	org.ActionAuditRead:    {on: []apigen.PermissionResourceType{onOrg}},
	// A permit is written by whoever the service allows without the
	// permits, so a permit cannot grant the right to write one.
	org.ActionPermitWrite: {on: []apigen.PermissionResourceType{onOrg}, withoutPermits: true},

	org.ActionOperatorRead:     {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOperatorRegister: {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOperatorUpdate:   {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOperatorDelete:   {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOperatorReissue:  {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOperatorDelegate: {on: []apigen.PermissionResourceType{onOrg}, decidedBy: decidedByDelegation},

	// The apps are read and installed on the organization, an
	// installation and its instances decided on the installation
	// (ADR-0192 decision 9). A declaration stays on the organization
	// until the bot domain takes it (#2082).
	org.ActionAppRead:            {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionAppCreate:          {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionAppUpdate:          {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionAppDelete:          {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionInstallationCreate: {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionInstallationRead:   {on: []apigen.PermissionResourceType{onOrg, kindInstallation}},
	org.ActionInstallationUpdate: {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionInstallationDelete: {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionInstanceRead:       {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionInstanceRegister:   {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionInstanceUpdate:     {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionInstanceReissue:    {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionInstanceDelete:     {on: []apigen.PermissionResourceType{kindInstallation}},
	org.ActionBotPlace:           {on: []apigen.PermissionResourceType{kindInstance}},
	org.ActionBotRegister:        {on: []apigen.PermissionResourceType{onOrg, kindBot}},
	org.ActionProductRead:        {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionProductWork:        {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionProductManage:      {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionProductOrder:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionChatRead:           {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionChatPost:           {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionBotChat:            {on: []apigen.PermissionResourceType{onOrg, kindBot}},
	org.ActionOrgEventRead:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionOrgMailSend:        {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionPresenceRead:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionPresenceReport:     {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionWorkRead:           {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionWorkGive:           {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionWorkUpdate:         {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionDocumentRead:       {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionDocumentComment:    {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionDocumentWrite:      {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionDocumentManage:     {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionDocumentErrand:     {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionTaskRead:           {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionTaskWrite:          {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionTaskErrand:         {on: []apigen.PermissionResourceType{onOrg}},

	org.ActionBotRead:   {on: []apigen.PermissionResourceType{onOrg, kindBot}},
	org.ActionBotWatch:  {on: []apigen.PermissionResourceType{kindBot}},
	org.ActionBotPcHost: {on: []apigen.PermissionResourceType{kindBot}},
	org.ActionBotRename: {on: []apigen.PermissionResourceType{kindBot}},
	org.ActionBotCreate: {on: []apigen.PermissionResourceType{onOrg}, decidedBy: decidedByGrant},
	// Applying a skill to the organization is decided on the organization
	// by Check alone; configuring one bot also takes a grant.
	org.ActionBotConfigure:         {on: []apigen.PermissionResourceType{onOrg, kindBot}, decidedBy: decidedByGrant, checkedOnOrg: true},
	org.ActionBotRecover:           {on: []apigen.PermissionResourceType{kindBot}, decidedBy: decidedByGrant},
	org.ActionBotReplace:           {on: []apigen.PermissionResourceType{kindBot}, decidedBy: decidedByGrant},
	org.ActionEmailDomainManage:    {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionEmailSend:            {on: []apigen.PermissionResourceType{onOrg, kindBot}},
	org.ActionEmailRead:            {on: []apigen.PermissionResourceType{onOrg, kindBot}},
	org.ActionBotExecutionRead:     {on: []apigen.PermissionResourceType{kindBot}, decidedBy: decidedByGrant},
	org.ActionBotTemplateRead:      {on: []apigen.PermissionResourceType{onOrg}},
	org.ActionBotTemplatePublish:   {on: []apigen.PermissionResourceType{onOrg}, decidedBy: decidedByGrant},
	org.ActionExecutionProfileRead: {on: []apigen.PermissionResourceType{onOrg}, decidedBy: decidedByGrant},
}

// CheckPermissions answers, for each pair asked, whether enforcement
// would allow the signed-in caller the action on the resource: the
// same policy service `Check` authorizeOn asks. It
// answers allow or deny and never why. An action a delegation grant
// also decides is denied where its mint's check denies and unknown
// where only the grant is left. iam:operator.delegate is answered by
// the check its write runs.
// Requires membership.
func (s *Server) CheckPermissions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.PermissionCheckRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if n := len(body.Checks); n == 0 || n > maxPermissionChecks {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "a permission check asks 1 to 50 pairs"))
		return
	}
	targets := make([]grn.GRN, len(body.Checks))
	for i, check := range body.Checks {
		if targets[i], err = permissionTarget(orgSlug, check); err != nil {
			writeError(w, err)
			return
		}
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		writeError(w, err)
		return
	}
	// A pair is a question nobody acts on, so each is asked as a probe
	// (ADR-0148 item 2).
	r = r.WithContext(policydecision.AsProbe(r.Context()))
	results, err := s.decideAll(r, c, body.Checks, targets)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.PermissionCheckAnswer{Results: results})
}

// byCheckAlone reports whether the policy service's Check is all that
// decides action on the pair's resource, the organization where nil.
func byCheckAlone(action string, resource *apigen.PermissionResource) bool {
	rule := actionRules[action]
	return rule.decidedBy == decidedByCheck || rule.checkedOnOrg && resource == nil
}

// partsAsked is what answers a pair naming action on resource: for a
// divided action (ADR-0473 decision 18) each part an operation asks on
// that kind of resource, and action itself for any other.
func partsAsked(action string, resource *apigen.PermissionResource) []string {
	kind := onOrg
	if resource != nil {
		kind = resource.Type
	}
	parts := slices.DeleteFunc(org.Parts(action), func(part string) bool {
		return !slices.Contains(actionRules[part].on, kind)
	})
	if len(parts) == 0 {
		return []string{action}
	}
	return parts
}

// decideAll answers the pairs in order. A pair naming a divided action
// is allowed where every part of it is, until no supported program
// sends the old name (ADR-0473 decision 18).
func (s *Server) decideAll(
	r *http.Request, c *caller, checks []apigen.PermissionCheck, targets []grn.GRN,
) ([]apigen.PermissionCheckResult, error) {
	results := make([]apigen.PermissionCheckResult, len(checks))
	var asked []apigen.PermissionCheck
	var on []grn.GRN
	var of []int
	for i, check := range checks {
		results[i] = apigen.PermissionCheckResult{
			Action: check.Action, Resource: check.Resource, Decision: apigen.DecisionAllow,
		}
		for _, action := range partsAsked(check.Action, check.Resource) {
			asked = append(asked, apigen.PermissionCheck{Action: action, Resource: check.Resource})
			on, of = append(on, targets[i]), append(of, i)
		}
	}
	decided, err := s.decideEach(r, c, asked, on)
	if err != nil {
		return nil, err
	}
	for j, d := range decided {
		// The first answer that is not allow stands, and a denial
		// stands over an unknown.
		if i := of[j]; d.Decision != apigen.DecisionAllow && results[i].Decision != apigen.DecisionDeny {
			results[i].Decision = d.Decision
		}
	}
	return results, nil
}

// decideEach answers the pairs in order. Those Check alone decides are
// asked in one batch, so the service reads the caller once for them
// all; each is still its own question, as `decide` would put it. One
// pair that cannot be decided fails the whole: a partial answer would
// read its missing pairs as decided.
func (s *Server) decideEach(
	r *http.Request, c *caller, checks []apigen.PermissionCheck, targets []grn.GRN,
) ([]apigen.PermissionCheckResult, error) {
	results := make([]apigen.PermissionCheckResult, len(checks))
	var batched []int
	var questions []policydecision.Question
	for i, check := range checks {
		results[i] = apigen.PermissionCheckResult{Action: check.Action, Resource: check.Resource}
		if org.IsAction(check.Action) && byCheckAlone(check.Action, check.Resource) {
			batched = append(batched, i)
			questions = append(questions, questionOf(r, c, targets[i], check.Action, nil))
			continue
		}
		decision, err := s.decide(r, c, targets[i], check.Action)
		if err != nil {
			return nil, err
		}
		results[i].Decision = decision
	}
	if len(questions) == 0 {
		return results, nil
	}
	decisions, err := s.decisions.Evaluations(r.Context(), questions)
	if err != nil {
		return nil, s.issuer.Undecided(r.Context(), questions[0], err)
	}
	for j, d := range decisions {
		// A batch denies a refused actor's entry alone; a single question
		// fails on it, and so does this.
		if d.ActorRefused {
			return nil, s.issuer.Undecided(r.Context(), questions[j], policydecision.ErrActorNotSubjects)
		}
		// Refused for another cause, as an action an older service
		// does not know: not decided, so not a denial.
		if d.Refused() {
			return nil, s.issuer.Undecided(r.Context(), questions[j],
				errorx.New(errorx.KindInternal, "the policy service refused the question"))
		}
		results[batched[j]].Decision = apigen.DecisionDeny
		if d.Allowed {
			results[batched[j]].Decision = apigen.DecisionAllow
		}
	}
	return results, nil
}

// decide answers one pair whose target permissionTarget accepted and
// Check does not decide alone, or that names no action garam defines.
func (s *Server) decide(r *http.Request, c *caller, target grn.GRN, action string) (apigen.PermissionDecision, error) {
	if !org.IsAction(action) {
		return apigen.DecisionDeny, nil
	}
	switch actionRules[action].decidedBy {
	case decidedByGrant:
		return s.decideAsMint(r, c, target, action)
	case decidedByDelegation:
		return s.decideAsDelegation(r, c)
	case decidedByCheck:
	}
	return "", errorx.New(errorx.KindInternal, action+" is decided by Check alone and is asked in the batch")
}

// decideAsMint answers a grant-decided action with the check its mint
// runs on the same actor, action and target. A deny there is final; an
// allow leaves the grant, which this operation does not read, so the
// answer is unknown.
func (s *Server) decideAsMint(r *http.Request, c *caller, target grn.GRN, action string) (apigen.PermissionDecision, error) {
	op, err := operator.ParseOperation(action)
	if err != nil {
		return "", err
	}
	err = s.authority.AuthorizeOperation(policydecision.AsProbe(r.Context()), c.user.GRN, c.org, target, op)
	switch {
	case err == nil:
		return apigen.DecisionUnknown, nil
	case errorx.IsKind(err, errorx.KindPermissionDenied):
		return apigen.DecisionDeny, nil
	}
	return "", err
}

// decideAsDelegation answers iam:operator.delegate with the check every
// write of a delegation runs, for the same actor and organization. That
// check is all of their authority, so it answers allow or deny.
func (s *Server) decideAsDelegation(r *http.Request, c *caller) (apigen.PermissionDecision, error) {
	err := s.authority.AuthorizeDelegation(policydecision.AsProbe(r.Context()), c.user.GRN, c.org)
	switch {
	case err == nil:
		return apigen.DecisionAllow, nil
	case errorx.IsKind(err, errorx.KindPermissionDenied):
		return apigen.DecisionDeny, nil
	}
	return "", err
}

// permissionTarget is the GRN enforcement checks a pair's resource as,
// built the way the operation addressing that resource builds it. No
// resource is the org itself. A defined action paired with a kind none
// of its operations address is refused: no operation asks that pair.
func permissionTarget(orgSlug string, check apigen.PermissionCheck) (grn.GRN, error) {
	kind := onOrg
	if check.Resource != nil {
		kind = check.Resource.Type
	}
	if org.IsAction(check.Action) && !slices.Contains(actionRules[check.Action].on, kind) {
		return grn.GRN{}, errorx.New(errorx.KindInvalidArgument,
			fmt.Sprintf("%s is not checked on %s", check.Action, kindName(kind)))
	}
	if check.Resource == nil {
		return orgGRN(orgSlug), nil
	}
	var g grn.GRN
	id := check.Resource.Id
	switch kind {
	case kindGroup:
		g = groupGRN(orgSlug, id)
	case kindProject:
		g = projectGRN(orgSlug, id)
	case kindBot:
		g = botGRN(orgSlug, id)
	case kindPolicy:
		g = policyGRN(orgSlug, id)
	case kindInstallation:
		g = grn.New(orgSlug, app.InstallationType, id)
	case kindInstance:
		g = grn.New(orgSlug, app.InstanceType, id)
	default:
		return grn.GRN{}, errorx.New(errorx.KindInvalidArgument, "unknown resource type")
	}
	return g, g.Validate()
}

// kindName is how a refusal names the kind a pair addressed.
func kindName(kind apigen.PermissionResourceType) string {
	if kind == onOrg {
		return "the organization"
	}
	return "a resource of type " + string(kind)
}
