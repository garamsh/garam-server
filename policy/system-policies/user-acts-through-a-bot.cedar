// A person is the principal of the four actions a bot does on a PC
// (`iam:message.send`, `iam:bot.tool-call`, `iam:bot.site-reach`,
// `iam:bot.secret-use`) only as the owner a bot acts for, whose own side
// of the question is asked beside the bot's (ADR-0374 decision 4). The
// policy service sets `acted` of such a question to whether it names an
// actor and overwrites any `acted` the caller sent, so a person who
// names none is denied whatever role they hold.
forbid (
  principal is Iam::User,
  action in [
    Iam::Action::"message.send",
    Iam::Action::"bot.tool-call",
    Iam::Action::"bot.site-reach",
    Iam::Action::"bot.secret-use"
  ],
  resource
) unless {
  context has acted && context.acted
};
