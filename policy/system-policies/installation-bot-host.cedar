// `iam:bot.host` held by an installation as a fixed policy of its app
// (ADR-0192 decision 7, ADR-0246 decision 1): the installation hosts
// bots on itself and on nothing else. An organization narrows it with a
// forbid.
permit (
  principal is Iam::Installation,
  action == Iam::Action::"bot.host",
  resource is Iam::Installation
) when {
  resource == principal &&
  principal has operations &&
  principal.operations.contains("iam:bot.host")
};
