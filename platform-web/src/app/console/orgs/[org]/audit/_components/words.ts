import "server-only";

import type { AccessLogLine } from "@/features/orgs";
import type { MessageKey, Translate } from "@/lib/messages";

// What a line says was done, in the console's words (ADR-0473 decision
// 12). An event's own name is never shown: one with no words is said by
// its kind.

type Values = AccessLogLine["after"];
type Said = { event: string; before?: Values; after?: Values };

const ROLE_EVENTS = ["updateOrgMember", "member_role_changed"];
const SKILL_EVENTS = ["applyOrgSkill", "skill_applied"];

const VERSIONED: Record<string, MessageKey> = {
  "rule.activated": "accessLog.ruleApplied",
  "rule.version-added": "accessLog.ruleSaved",
  "rule.rolled-back": "accessLog.ruleBack",
};

const OF_MEMBER: Record<string, MessageKey> = {
  addGroupMember: "accessLog.addedTeam",
  removeGroupMember: "accessLog.removedTeam",
  addProjectMember: "accessLog.addedProject",
  removeProjectMember: "accessLog.removedProject",
};

/** The words under `key`, or undefined where there are none. */
export function worded(
  t: Translate,
  key: string,
  values?: Record<string, string | number>,
): string | undefined {
  const said = t(key as MessageKey, values);
  return said === key ? undefined : said;
}

function changed(t: Translate, said: Said, member?: string) {
  const { event, after } = said;
  const role = after?.role;
  if (ROLE_EVENTS.includes(event) && role) {
    const name = worded(t, `shared.role.${role}`);
    if (name) return t("accessLog.roleChanged", { role: name });
  }
  const version = after?.version;
  if (version !== undefined) {
    const versioned = VERSIONED[event];
    if (versioned) return t(versioned, { version });
    if (SKILL_EVENTS.includes(event)) {
      return t("accessLog.skillApplied", { version });
    }
  }
  if (event === "updateOrg" && after?.on !== undefined) {
    return t(after.on ? "accessLog.settingOn" : "accessLog.settingOff");
  }
  const joined = OF_MEMBER[event];
  if (joined && member) return t(joined, { name: member });
  return undefined;
}

/** The sentence of a line's event. */
export function eventWords(t: Translate, line: AccessLogLine): string {
  const byKind =
    worded(t, `accessLog.kind.${line.kind}`) ?? t("accessLog.other");
  // A refusal's event is the action that was asked for.
  if (line.result === "denied") {
    return worded(t, `accessLog.tried.${line.event}`) ?? byKind;
  }
  if (line.event === "connection.call" && line.call?.reads) {
    return t("accessLog.readThrough");
  }
  const said =
    changed(t, line, line.member?.name) ??
    worded(t, `accessLog.did.${line.event}`) ??
    byKind;
  if (!line.undoes) return said;
  const undone =
    changed(t, line.undoes) ??
    worded(t, `accessLog.did.${line.undoes.event}`) ??
    byKind;
  return t("accessLog.undid", { event: undone });
}
