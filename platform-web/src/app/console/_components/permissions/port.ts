import { unstable_rethrow } from "next/navigation";
import { useMemo } from "react";

import type { PermissionsEnv } from "@garam/design/permissions/env.tsx";
import type { PermissionsPort } from "@garam/design/permissions/port.ts";

import {
  activateRule,
  checkPolicy,
  createRule,
  makeRuleVersionCurrent,
  readRule,
  readRuleHistory,
  readRuleNames,
  readRules,
  removeRule,
  renameRule,
  saveRuleVersion,
  stopRule,
  testPermissions,
  type PermissionAnswer,
} from "@/features/orgs/actions";
import type { MessageKey } from "@/lib/messages";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

/** The data of an answer, or its refusal thrown as words. */
export async function taken<T>(
  answer: Promise<PermissionAnswer<T>>,
): Promise<T> {
  let found: PermissionAnswer<T>;
  try {
    found = await answer;
  } catch (error) {
    unstable_rethrow(error);
    console.error(error);
    throw new Error("");
  }
  if (found.ok) return found.data;
  throw new Error(found.message);
}

/** The console's answers to the permissions screens. */
export const permissionsPort: PermissionsPort = {
  rules: (org) => taken(readRules(org)),
  rule: (org, rule) => taken(readRule(org, rule)),
  names: (org) => taken(readRuleNames(org)),
  history: (org, rule, page) => taken(readRuleHistory(org, rule, page ?? "")),
  remove: async (org, rule) => {
    await taken(removeRule(org, rule));
  },
  stop: async (org, rule) => {
    await taken(stopRule(org, rule));
  },
  activate: async (org, rule) => {
    await taken(activateRule(org, rule));
  },
  use: async (org, rule, version) => {
    await taken(makeRuleVersionCurrent(org, rule, version));
  },
  ask: (org, of, question) =>
    testPermissions(org, {
      ...question,
      draft: {
        kind: of.effect === "block" ? "guardrail" : "permit",
        text: of.text,
        policy: of.rule,
      },
    }),
};

/** What the editor writes through, beside the port. */
export const ruleWrites = {
  check: (org: string) => (kind: string, draft: object) =>
    checkPolicy(org, { kind: kind as "permit" | "guardrail", ...draft }),
  create: (org: string, draft: Parameters<typeof createRule>[1]) =>
    taken(createRule(org, draft)),
  save: (
    org: string,
    rule: string,
    draft: Parameters<typeof saveRuleVersion>[2],
  ) => taken(saveRuleVersion(org, rule, draft)),
  /** Writes what an edit changed: the name, a new version, or both. */
  edit: async (
    org: string,
    rule: string,
    before: { name: string; text: string },
    draft: Parameters<typeof saveRuleVersion>[2] & { name: string },
  ) => {
    if (draft.name !== before.name) {
      await taken(renameRule(org, rule, draft.name));
    }
    if (draft.text !== before.text) {
      await taken(
        saveRuleVersion(org, rule, {
          effect: draft.effect,
          text: draft.text,
        }),
      );
    }
  },
};

const LABEL = {
  action: "permissions.action.",
  key: "permissions.key.",
  kind: "permissions.kind.",
} as const;

/** The words of the permissions screens, in the console's catalogue. */
export function usePermissionsEnv(): PermissionsEnv {
  const translate = useTranslator();
  const locale = useLocale();
  return useMemo(
    () => ({
      locale,
      t: (word, values) =>
        translate(`permissions.${word}` as MessageKey, values),
      // An identifier no word is written for is said as it is.
      label: (what, id) => {
        const key = `${LABEL[what]}${id}`;
        const word = translate(key as MessageKey);
        return word === key ? id : word;
      },
      why: (error) =>
        error instanceof Error && error.message
          ? error.message
          : translate("permissions.why.unreachable"),
    }),
    [translate, locale],
  );
}
