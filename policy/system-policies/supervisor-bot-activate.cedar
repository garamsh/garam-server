// `iam:bot.activate` for the bot a supervisor holds, and for no
// other (ADR-0164). A guardrail of the bot's organization forbids it
// as it does any principal's.
permit (
  principal is Iam::Supervisor,
  action == Iam::Action::"bot.activate",
  resource
) when {
  principal has bot &&
  principal.bot == resource
};
