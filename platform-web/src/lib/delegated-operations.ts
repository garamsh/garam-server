import type { components } from "@garam/platform-sdk-ts/api";

import type { MessageKey } from "@/lib/messages";

/** One operation a hosted operator's grant can carry. */
type DelegatedOperation = components["schemas"]["DelegatedOperation"];

/**
 * What each operation a grant can carry is called wherever a sentence
 * names it, as the catalogue key of its words. A raw action string is
 * never read by a person, so every operation has its words and the
 * console spells none twice.
 */
export const DELEGATED_OPERATION_LABEL: Record<DelegatedOperation, MessageKey> =
  {
    "iam:bot.create": "delegation.op.botCreate",
    "iam:bot.configure": "delegation.op.botConfigure",
    "iam:bot.activate": "delegation.op.botActivate",
    "iam:bot.recover": "delegation.op.botRecover",
    "iam:bot-template.read": "delegation.op.templateRead",
    "iam:bot-template.publish": "delegation.op.templatePublish",
    "iam:execution-profile.read": "delegation.op.profileRead",
    "iam:bot.execution-read": "delegation.op.executionRead",
    "iam:operator.read": "delegation.op.operatorRead",
    "iam:bot.replace": "delegation.op.botReplace",
  };
