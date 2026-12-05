// `iam:agent-template.publish` delegated to an operator of the
// resource's organization (ADR-0146). A guardrail of that
// organization forbids it as it does any principal's.
// Its `bot` name is permitted the same way (ADR-0203).
permit (
  principal is Iam::Operator,
  action in [Iam::Action::"agent-template.publish", Iam::Action::"bot-template.publish"],
  resource
) when {
  principal has operations &&
  (principal.operations.contains("iam:agent-template.publish") ||
   principal.operations.contains("iam:bot-template.publish")) &&
  principal.org == resource.org
};
