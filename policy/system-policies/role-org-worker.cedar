// The worker role over an organization and all it contains: the work a
// bot does there, which the platform links to every live bot
// (ADR-0351). An organization narrows it with a forbid, and tenant
// isolation holds the organization boundary.
permit (
  principal in ?principal,
  action in Iam::Action::"role-worker",
  resource in ?resource
);
