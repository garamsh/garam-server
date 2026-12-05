// `iam:agent.activate` for the agent a supervisor holds, and for no
// other (ADR-0164). A guardrail of the agent's organization forbids it
// as it does any principal's.
// Its `bot` name is permitted the same way (ADR-0203).
permit (
  principal is Iam::Supervisor,
  action in [Iam::Action::"agent.activate", Iam::Action::"bot.activate"],
  resource
) when {
  (principal has agent && principal.agent == resource) ||
  (principal has bot && principal.bot == resource)
};
