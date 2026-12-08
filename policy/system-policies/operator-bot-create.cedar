// `iam:bot.create` delegated to an operator of the resource's
// organization (ADR-0146). A guardrail of that organization forbids
// it as it does any principal's.
permit (
  principal is Iam::Operator,
  action == Iam::Action::"bot.create",
  resource
) when {
  principal has operations &&
  principal.operations.contains("iam:bot.create") &&
  principal.org == resource.org
};
