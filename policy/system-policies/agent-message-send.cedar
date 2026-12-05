// An agent nobody has written a policy for goes on sending inside its
// organization, and an organization narrows that with a forbid
// (ADR-0024). Tenant isolation holds the organization boundary.
// The same between two bots; a send mixes neither (ADR-0203).
permit (
  principal,
  action == Iam::Action::"message.send",
  resource
) when {
  (principal is Iam::Agent && resource is Iam::Agent) ||
  (principal is Iam::Bot && resource is Iam::Bot)
};
