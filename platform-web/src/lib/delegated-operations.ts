import type { components } from "@garam/platform-sdk-ts/api";

/** One operation a hosted operator's grant can carry. */
type DelegatedOperation = components["schemas"]["DelegatedOperation"];

/**
 * What each operation a grant can carry is called wherever a sentence
 * names it. A raw action string is never read by a person, so every
 * operation has its words here and the console spells none twice.
 */
export const DELEGATED_OPERATION_LABEL: Record<DelegatedOperation, string> = {
  "iam:bot.create": "Create agents from published templates",
  "iam:bot.configure": "Configure an agent's execution",
  "iam:bot.activate": "Activate an agent's runtime generation",
  "iam:bot.recover": "Recover an agent's credential",
  "iam:bot-template.read": "Read published templates",
  "iam:bot-template.publish": "Publish template versions",
  "iam:execution-profile.read": "Read execution profiles",
  "iam:bot.execution-read": "Read an agent's execution",
  "iam:operator.read": "Read operator status",
  "iam:bot.replace": "Move an agent to another controller",
};
