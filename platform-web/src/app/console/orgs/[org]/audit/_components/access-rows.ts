import "server-only";

import {
  isPerson,
  listIamPolicies,
  lookupAgents,
  lookupGroups,
  lookupOrgMembers,
  lookupProjects,
  getOrg,
  personNames,
  slugFromGrn,
  type AuditRecord,
  type BotAccess,
  type OrgEvent,
} from "@/features/orgs";
import { parseGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey, type Translate } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import type { Entry } from "./entry";

/** The words of a request: what a row is said in and when it was. */
export async function readWording() {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const format = new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone,
  });
  return {
    t: translator(locale),
    when: (at: string) => format.format(new Date(at)),
  };
}

export type Wording = Awaited<ReturnType<typeof readWording>>;

// The actions the person is asked about by these names elsewhere.
const ACTIONS: Record<string, MessageKey> = {
  "iam:org.update": "audit.can.update",
  "iam:org.invite": "audit.can.invite",
  "iam:org.edit": "audit.can.update",
  "iam:org.invitation-manage": "audit.can.invite",
  "iam:group.create": "audit.can.group",
  "iam:policy.create": "audit.can.rule",
  "iam:operator.register": "audit.can.cluster",
  "iam:bot.create": "audit.can.bot",
  "iam:audit.read": "audit.can.audit",
};

// Any other action is said as what it is on and what is done to it.
function actionWords(t: Translate, action: string): string | undefined {
  if (ACTIONS[action]) return t(ACTIONS[action]);
  const [, noun, verb] = /^iam:(\w+)\.(\w+)$/.exec(action) ?? [];
  const word = (key: string) => {
    const said = t(key as MessageKey);
    return said === key ? undefined : said;
  };
  const on = noun && word(`audit.noun.${noun}`);
  const done = verb && word(`audit.verb.${verb}`);
  return on && done ? t("audit.action", { noun: on, verb: done }) : undefined;
}

/**
 * What the organization calls the object of a GRN: its people, teams,
 * projects, bots, policies and itself. One whose object is gone or
 * unread has no name, and is left out of its row.
 */
export async function readNames(
  org: string,
  records: readonly AuditRecord[],
  t: Translate,
): Promise<(value: string) => string | undefined> {
  const [organization, members, groups, projects, agents, policies] =
    await Promise.all([
      getOrg(org),
      lookupOrgMembers(org),
      lookupGroups(org),
      lookupProjects(org),
      lookupAgents(org),
      listIamPolicies(org),
    ]);
  const names = new Map<string, string>();
  if (organization.status === "ok") {
    names.set(`org/${org}`, organization.data.name);
  }
  if (members.status === "ok") {
    // Everybody a record names is a member or was one.
    const nameOf = personNames(t, members);
    const named = [
      ...members.data.map((member) => member.userGrn),
      ...records.flatMap((record) => [
        record.subject,
        record.resource,
        record.trial?.by ?? "",
      ]),
    ];
    for (const grn of named.filter(isPerson)) {
      names.set(`user/${slugFromGrn(grn)}`, nameOf(grn));
    }
  }
  if (groups.status === "ok") {
    for (const group of groups.data) {
      names.set(`group/${slugFromGrn(group.grn)}`, group.name);
    }
  }
  if (projects.status === "ok") {
    for (const project of projects.data) {
      names.set(`project/${slugFromGrn(project.grn)}`, project.name);
    }
  }
  if (agents.status === "ok") {
    for (const agent of agents.data) {
      if (agent.name) names.set(`agent/${slugFromGrn(agent.grn)}`, agent.name);
    }
  }
  if (policies.status === "ok") {
    for (const policy of policies.data) {
      names.set(`policy/${policy.id}`, policy.name);
    }
  }
  return (value) => {
    const grn = parseGrn(value);
    return grn === null
      ? undefined
      : names.get(`${grn.serviceType}/${grn.identifier}`);
  };
}

// What a record adds to its outcome: the version a write wrote or
// moved to, or how many denials it stands for.
function added(t: Translate, record: AuditRecord): string | undefined {
  if (record.kind === "write") {
    if (record.versionTo === 0) return undefined;
    return record.versionFrom === 0
      ? t("audit.versionTo", { to: record.versionTo })
      : t("audit.versionRange", {
          from: record.versionFrom,
          to: record.versionTo,
        });
  }
  if (
    (record.kind === "denial" || record.kind === "trial") &&
    record.count > 1
  ) {
    return t("audit.times", { count: record.count });
  }
  return undefined;
}

/** The policy service's records as rows of the access log. */
export function recordEntries(
  records: readonly AuditRecord[],
  nameOf: (value: string) => string | undefined,
  { t, when }: Wording,
): Entry[] {
  return records.map((record) => {
    const overflow =
      record.kind === "denial-overflow"
        ? record.day
          ? t("audit.notStoredOn", {
              count: record.count,
              day: record.day.slice(0, 10),
            })
          : t("audit.notStored", { count: record.count })
        : undefined;
    const outcome = t(`audit.outcome.${record.outcome}` as MessageKey);
    // A trial decided nothing: its row says so before its action, and
    // carries who asked and both answers in the place of an outcome.
    const { trial } = record;
    const tried = trial && [
      t("audit.trial.by", { who: nameOf(trial.by) ?? trial.by }),
      t("audit.trial.now", {
        decision: t(`audit.trial.decision.${trial.now}`),
      }),
      t("audit.trial.applied", {
        decision: t(`audit.trial.decision.${trial.applied}`),
      }),
    ];
    const action = actionWords(t, record.action);
    const policies = record.policyIds.flatMap((id) => nameOf(id) ?? []);
    return {
      id: `record-${record.id}`,
      title: trial
        ? t("audit.trial.title", { action: action ?? record.action })
        : (overflow ??
          action ??
          (record.action || t(`audit.kind.${record.kind}`))),
      detail:
        [
          nameOf(record.subject),
          nameOf(record.resource),
          ...(tried ?? [
            outcome.startsWith("audit.outcome.") ? record.outcome : outcome,
          ]),
          added(t, record),
          ...policies,
        ]
          .filter(Boolean)
          .join(", ") || undefined,
      at: record.lastAt,
      when: when(record.lastAt),
      // A connector's own check of what it may do: kept, and folded
      // away until asked, since they would bury what people did.
      appCheck:
        record.kind === "denial" &&
        parseGrn(record.subject)?.serviceType === "installation",
    };
  });
}

// What happened, in a sentence.
function happened(event: OrgEvent, t: Translate): string {
  const who = event.whoName;
  switch (event.kind) {
    case "member_joined":
      return t("audit.event.memberJoined", {
        who,
        role: t(`shared.role.${event.detail as "owner" | "admin" | "member"}`),
      });
    case "invitation_accepted":
      return t("audit.event.invitationAccepted", {
        who,
        role: t(`shared.role.${event.detail as "owner" | "admin" | "member"}`),
      });
    case "bot_registered":
      return t("audit.event.botRegistered", { who, bot: event.detail });
    case "bot_ended":
      return t("audit.event.botEnded", { who, bot: event.detail });
    case "mail_sent":
      return t("audit.event.mailSent", { who, subject: event.detail });
    case "bot_model_limit": {
      // detail is `<route> <model> <limit>` (garam#3103).
      const [route = "", model = "", limit = ""] = event.detail.split(" ");
      return t("audit.event.botModelLimit", {
        who,
        model,
        route,
        limit:
          limit === "tokensPerDay"
            ? t("botModelUsage.limitName.tokens")
            : t("botModelUsage.limitName.requests"),
      });
    }
    case "app_deleted":
      return t("audit.event.appDeleted", { who, connector: event.detail });
    case "app_unpublished":
      return t("audit.event.appUnpublished", { who, connector: event.detail });
    case "app_owner_deleted":
      return t("audit.event.appOwnerDeleted", {
        who,
        connector: event.detail,
      });
  }
}

/** The organization's events as rows of the access log. */
export function eventEntries(
  events: readonly OrgEvent[],
  { t, when }: Wording,
): Entry[] {
  return events.map((event) => {
    const said = happened(event, t);
    return {
      id: `event-${event.id}`,
      title:
        event.botsLeft === undefined
          ? said
          : t("audit.event.botsLeft", { event: said, n: event.botsLeft }),
      at: event.at,
      when: when(event.at),
    };
  });
}

/** The openings of registered bots as rows. */
export function openingEntries(
  openings: readonly BotAccess[],
  { t, when }: Wording,
): Entry[] {
  return openings.map((entry) => ({
    id: entry.id,
    title: t(`audit.opened.${entry.target}`, {
      bot: entry.botName || entry.bot,
    }),
    detail: t(`audit.actor.${entry.actor}`),
    at: entry.openedAt,
    when: when(entry.openedAt),
  }));
}
