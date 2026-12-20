package bot

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TrustPolicy is the trusted signers an organization keeps for its
// clusters: the spec of the cluster's TrustPolicy named default, which every
// declarations answer to the organization's instances carries
// (DECL-17). It holds no secret.
type TrustPolicy = connection.TrustPolicySpec

// The values of a report's connector.trustPolicyAccess (REP-13). A
// report without one is read as TrustPolicyAccessNone.
const (
	TrustPolicyAccessNone  = connection.TrustPolicyAccessNone
	TrustPolicyAccessRead  = connection.TrustPolicyAccessRead
	TrustPolicyAccessWrite = connection.TrustPolicyAccessWrite
)

var trustPolicyAccesses = []string{TrustPolicyAccessNone, TrustPolicyAccessRead, TrustPolicyAccessWrite}

// The bounds of a TrustPolicy an organization keeps, those of the
// browser API's TrustPolicySpec.
const (
	trustPolicyMaxItems       = 32
	trustPolicyMaxPEM         = 16384
	trustPolicyMaxIdentity    = 1024
	trustPolicyMaxTrustedRoot = 262144
)

// InstanceTrustPolicy is what an instance's latest report says of its
// cluster's TrustPolicy: the connector's access, never empty, and the
// policy it read there, display data kept as it came (REP-9).
type InstanceTrustPolicy struct {
	Instance grn.GRN
	Name     string
	Access   string
	Policy   json.RawMessage
}

// TrustPolicyStore keeps an organization's trusted signers.
type TrustPolicyStore interface {
	// TrustPolicy answers org's trusted signers, nil where it keeps
	// none.
	TrustPolicy(ctx context.Context, org grn.GRN) (*TrustPolicy, error)
	// InstanceTrustPolicy answers the trusted signers of the
	// organization instance belongs to, nil where it keeps none.
	InstanceTrustPolicy(ctx context.Context, instance grn.GRN) (*TrustPolicy, error)
	// PutTrustPolicy keeps p as org's trusted signers, and DeleteTrustPolicy
	// keeps none; either wakes every held poll of org's instances.
	PutTrustPolicy(ctx context.Context, org grn.GRN, p TrustPolicy) error
	DeleteTrustPolicy(ctx context.Context, org grn.GRN) error
	// InstanceTrustPolicies answers, for each of org's instances that
	// reported, what its latest report says of its cluster's policy.
	InstanceTrustPolicies(ctx context.Context, org grn.GRN) ([]InstanceTrustPolicy, error)
}

// ValidateTrustPolicy refuses a policy past the bounds the browser API
// states, a keyless identity that names no issuer or no subject, a
// regular expression that does not compile, or a trusted root that is
// not JSON. A key or certificate is kept as given and not parsed:
// the cluster's executor reads it.
func ValidateTrustPolicy(p TrustPolicy) error {
	lists := []struct {
		name  string
		items []string
		max   int
	}{
		{"cosign.publicKeys", p.Cosign.PublicKeys, trustPolicyMaxPEM},
		{"notation.certificates", p.Notation.Certificates, trustPolicyMaxPEM},
		{"notation.identities", p.Notation.Identities, trustPolicyMaxIdentity},
	}
	for _, l := range lists {
		if len(l.items) > trustPolicyMaxItems {
			return invalidTrustPolicy(l.name + " holds more than " + strconv.Itoa(trustPolicyMaxItems) + " entries")
		}
		if slices.ContainsFunc(l.items, func(s string) bool { return s == "" || len(s) > l.max }) {
			return invalidTrustPolicy(l.name + " holds an empty entry or one over " + strconv.Itoa(l.max) + " bytes")
		}
	}
	if len(p.Cosign.Identities) > trustPolicyMaxItems {
		return invalidTrustPolicy("cosign.identities holds more than " + strconv.Itoa(trustPolicyMaxItems) + " entries")
	}
	for _, id := range p.Cosign.Identities {
		if err := validateIdentity(id); err != nil {
			return err
		}
	}
	if root := p.Cosign.TrustedRoot; root != "" && (len(root) > trustPolicyMaxTrustedRoot || !json.Valid([]byte(root))) {
		return invalidTrustPolicy("cosign.trustedRoot is not JSON of at most " +
			strconv.Itoa(trustPolicyMaxTrustedRoot) + " bytes")
	}
	return nil
}

func validateIdentity(id connection.CosignIdentity) error {
	if (id.Issuer == "" && id.IssuerRegExp == "") || (id.Subject == "" && id.SubjectRegExp == "") {
		return invalidTrustPolicy("a cosign identity names no issuer or no subject")
	}
	for _, field := range []string{id.Issuer, id.IssuerRegExp, id.Subject, id.SubjectRegExp} {
		if len(field) > trustPolicyMaxIdentity {
			return invalidTrustPolicy("a cosign identity's field is over " + strconv.Itoa(trustPolicyMaxIdentity) + " bytes")
		}
	}
	for _, expression := range []string{id.IssuerRegExp, id.SubjectRegExp} {
		if _, err := regexp.Compile(expression); err != nil {
			return invalidTrustPolicy("a cosign identity's regular expression does not compile")
		}
	}
	return nil
}

func invalidTrustPolicy(message string) error {
	return errorx.New(errorx.KindInvalidArgument, "trust policy: "+message)
}
