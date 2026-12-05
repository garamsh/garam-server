// `iam:agent.execution-read` delegated to an operator of the
// resource's organization (ADR-0146). A guardrail of that
// organization forbids it as it does any principal's.
// Its `bot` name is permitted the same way (ADR-0203).
permit (
  principal is Iam::Operator,
  action in [Iam::Action::"agent.execution-read", Iam::Action::"bot.execution-read"],
  resource
) when {
  principal has operations &&
  (principal.operations.contains("iam:agent.execution-read") ||
   principal.operations.contains("iam:bot.execution-read")) &&
  principal.org == resource.org
};
