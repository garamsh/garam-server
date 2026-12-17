// A bot nobody has written a policy for goes on calling a tool,
// reaching a site and using a secret on its PC, and an organization
// narrows that with a forbid on `context.tool`, `context.site` or
// `context.secret` (ADR-0248). The PC's own rules stand beside this:
// the desktop combines the two with deny winning, so this permit never
// lifts a PC deny. Tenant isolation holds the organization boundary: it forbids a bot
// asking about a bot of another organization, which this permit would
// otherwise allow (the bot_pc_actions test of a cross-organization pair).
permit (
  principal is Iam::Bot,
  action in [
    Iam::Action::"bot.tool-call",
    Iam::Action::"bot.site-reach",
    Iam::Action::"bot.secret-use"
  ],
  resource is Iam::Bot
);
