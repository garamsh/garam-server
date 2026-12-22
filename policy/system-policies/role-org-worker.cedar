// The worker role over an organization and all it contains: the work a
// bot does there, which the platform links to every live bot
// (ADR-0351). An organization narrows it with a forbid, and tenant
// isolation holds the organization boundary.
// It passes over a page shared "only to those listed" and what is under
// one, which alone of the resources are in the organization's members:
// there the role a share gives is the most a principal holds (ADR-0373).
permit (
  principal in ?principal,
  action in Iam::Action::"role-worker",
  resource in ?resource
) unless {
  resource is Iam::Document && resource in resource.org.members
};
