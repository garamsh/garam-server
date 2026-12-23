// The words of an org bot's model usage (garam#3103), in English, worded
// as the desktop's Secrets screen words a bot's model usage (ADR-0304).
// Merged into `en` in en.ts.
export const botModelUsageEn = {
  "botModelUsage.title": "Model usage",
  "botModelUsage.period": "This month, since {since}",
  "botModelUsage.none": "This bot has used no model this month.",
  "botModelUsage.refused": "Model usage is not shown to you.",
  "botModelUsage.unread": "garam could not read this bot's model usage.",
  "botModelUsage.model": "{model} through {route}",
  "botModelUsage.usageLine": "{requests}, {input}, {output}, {refused} refused",
  "botModelUsage.requests.one": "{count} request",
  "botModelUsage.requests.other": "{count} requests",
  "botModelUsage.tokensIn.one": "{count} token in",
  "botModelUsage.tokensIn.other": "{count} tokens in",
  "botModelUsage.tokensOut.one": "{count} token out",
  "botModelUsage.tokensOut.other": "{count} tokens out",
  "botModelUsage.limitsReached.one": "reached a limit {count} time, the last",
  "botModelUsage.limitsReached.other":
    "reached a limit {count} times, the last",
  "botModelUsage.limitName.requests": "requests per minute",
  "botModelUsage.limitName.tokens": "tokens per day",
  "botModelUsage.note":
    "Model usage is as the cluster's LLM gateway reports it, for your information. It never counts toward a plan.",
} as const;
