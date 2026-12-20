import type { IamPolicyKind } from "@/features/orgs";
import type { MessageKey } from "@/lib/messages";

/** What a policy is, as the catalogue key of the word the console shows. */
export const POLICY_KIND_LABEL: Record<IamPolicyKind, MessageKey> = {
  "role-link": "permissions.kind.role-link",
  guardrail: "permissions.kind.guardrail",
  permit: "permissions.kind.permit",
};
