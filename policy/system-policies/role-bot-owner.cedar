// The owner role over one bot and nothing else: what the member who
// registered the bot does with it, held through the link the platform
// writes when the registration is requested (ADR-0351). `resource ==`
// keeps it on that bot, so it reaches no other.
permit (
  principal in ?principal,
  action in Iam::Action::"role-bot-owner",
  resource == ?resource
);
