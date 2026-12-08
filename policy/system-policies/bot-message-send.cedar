// A bot nobody has written a policy for goes on sending inside its
// organization, and an organization narrows that with a forbid
// (ADR-0024). Tenant isolation holds the organization boundary.
permit (
  principal is Iam::Bot,
  action == Iam::Action::"message.send",
  resource is Iam::Bot
);
