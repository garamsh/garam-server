// `iam:message.send` held by an installation as a fixed policy of its
// app (ADR-0192 decision 7, ADR-0129 decisions 4 and 5): agents and
// bots (ADR-0203) of its own organization alone. An organization narrows it with a forbid.
permit (
  principal is Iam::Installation,
  action == Iam::Action::"message.send",
  resource
) when {
  (resource is Iam::Agent || resource is Iam::Bot) &&
  principal has operations &&
  principal.operations.contains("iam:message.send") &&
  principal.org == resource.org
};
