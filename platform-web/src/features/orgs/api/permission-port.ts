"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import type { EditorNames } from "@garam/design/permissions/model.ts";
import type {
  Effect,
  Rule,
  RuleBody,
  RuleDetail,
  RuleDid,
  RuleHistory,
} from "@garam/design/permissions/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import { garamFetchAuthenticated } from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { isPerson, personNames } from "../person-name";
import { listAuditRecords, type AuditRecord } from "./audit";
import { checkPolicy } from "./check-policy";
import { layOutPolicies } from "./lay-out-policies";
import { getOrg, lookupOrgMembers, orgPath } from "./orgs";
import {
  answer,
  UnreadError,
  type PermissionAnswer,
} from "./permission-answer";
import { creatableKinds, WRITE_ACTION } from "./policy-actions";
import { DIVIDED_ACTIONS, actionsNamed } from "@/lib/policy-text";
import { readPolicyNames } from "./policy-names";
import {
  getIamPolicy,
  listIamPolicies,
  type IamPolicy,
  type IamPolicyBody,
  type IamPolicyKind,
} from "./policies";
import {
  namedIn,
  ROLE_WORDS,
  ruleName,
  ruleSays,
  type Named,
} from "./rule-name";

export type { PermissionAnswer };

type Schemas = components["schemas"];

// More stored versions than this are compared as they were written: each
// one laid out is a check, and a person has sixty a minute (ADR-0438).
const MOST_LAID_OUT = 10;

const KIND_OF = { allow: "permit", block: "guardrail" } as const;

const effectOf = (kind: IamPolicyKind): Effect =>
  kind === "guardrail" ? "block" : "allow";

const policiesPath = (org: string) => `/orgs/${orgPath(org)}/iam-policies`;

const policyPath = (org: string, rule: string) =>
  `${policiesPath(org)}/${orgPath(rule)}`;

const post = (body?: unknown): RequestInit =>
  body === undefined
    ? { method: "POST" }
    : {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(body),
      };

const changed = (org: string) =>
  revalidatePath(`/console/orgs/${org}/permissions`, "layout");

/** The actions a write on any rule is taken as, asked at once. */
async function writes(org: string) {
  const actions = new Set(
    Object.values(WRITE_ACTION).flatMap(({ write, remove }) => [write, remove]),
  );
  return checkPermissions(
    org,
    Object.fromEntries([...actions].map((action) => [action, { action }])),
  );
}

function ruleOf(
  policy: IamPolicy,
  may: Awaited<ReturnType<typeof writes>>,
  named: Named,
): Rule {
  return {
    id: policy.id,
    name: ruleName(policy, named),
    says: ruleSays(policy, named),
    changed: policy.updatedAt
      ? {
          at: policy.updatedAt,
          by: policy.updatedBy ? named.person(policy.updatedBy) : undefined,
        }
      : undefined,
    effect: effectOf(policy.kind),
    draft: policy.status === "draft",
    origin: policy.managedBy,
    // Any value of `managedBy` says something else wrote the rule.
    removable:
      policy.managedBy === undefined &&
      may.get(WRITE_ACTION[policy.kind].remove) !== "denied",
  };
}

async function organization(org: string) {
  const found = await getOrg(org);
  if (found.status !== "ok") throw new UnreadError(found.status);
  return found.data;
}

export async function readRules(org: string): Promise<
  PermissionAnswer<{
    items: Rule[];
    mayCreate: boolean;
    names?: EditorNames;
  }>
> {
  return answer(async () => {
    const t = translator(await readLocale());
    const [read, may, creatable, members] = await Promise.all([
      listIamPolicies(org),
      writes(org),
      creatableKinds(org),
      lookupOrgMembers(org),
    ]);
    // Said as a refusal, never shown as an empty list.
    if (read.status !== "ok") throw new UnreadError(read.status);
    const named = await namedIn(t, org, members, read.data);
    return {
      items: read.data.map((policy) => ruleOf(policy, may, named)),
      mayCreate: creatable.length > 0,
      names: named.names,
    };
  });
}

export async function readRuleNames(
  org: string,
): Promise<PermissionAnswer<EditorNames>> {
  return answer(async () => readPolicyNames(org, await organization(org)));
}

export async function readRule(
  org: string,
  rule: string,
): Promise<PermissionAnswer<RuleDetail>> {
  return answer(async () => {
    const t = translator(await readLocale());
    const [read, may, members, names] = await Promise.all([
      getIamPolicy(org, rule),
      writes(org),
      lookupOrgMembers(org),
      readPolicyNames(org, await organization(org)),
    ]);
    if (read.status !== "ok") throw new UnreadError(read.status);
    const { policy, versions } = read.data;

    const named = new Map(
      [
        names.org,
        ...names.members,
        ...names.teams,
        ...names.bots,
        ...names.projects,
      ].map((one) => [one.grn, one.name]),
    );
    const nameOf = (grn: string) => named.get(grn) ?? slugFromGrn(grn);
    const roleBody = (
      link: Extract<IamPolicyBody, { kind: "role-link" }>["roleLink"],
    ): RuleBody => ({
      kind: "role",
      role: Object.hasOwn(ROLE_WORDS, link.role)
        ? t(ROLE_WORDS[link.role])
        : link.role,
      subject: nameOf(link.principal),
      over: nameOf(link.resource),
    });

    // The current text is read into choices, and laid out with the rest
    // so that two compared differ in what they say.
    const current = versions.find(
      (one) => one.version === policy.defaultVersion,
    )?.body;
    const checked =
      current && current.kind !== "role-link"
        ? await checkPolicy(org, { kind: current.kind, text: current.text })
        : undefined;
    const texts = versions.map((one) =>
      one.body.kind === "role-link" ? "" : one.body.text,
    );
    const laid =
      checked?.status === "ok" &&
      checked.text !== undefined &&
      policy.kind !== "role-link" &&
      versions.length > 1 &&
      versions.length <= MOST_LAID_OUT
        ? await layOutPolicies(org, policy.kind, texts)
        : texts.map((text) => ({ text, choices: undefined }));

    const authors = personNames(t, members);
    // Only the name is shown here, which no text takes part in.
    const linked = {
      ...policy,
      body: current?.kind === "role-link" ? current : undefined,
    };
    return {
      rule: ruleOf(linked, may, await namedIn(t, org, members, [linked])),
      current: policy.defaultVersion,
      versions: versions.map((one, at) => {
        const inUse = one.version === policy.defaultVersion;
        const ok = inUse && checked?.status === "ok" ? checked : undefined;
        return {
          version: one.version,
          author: isPerson(one.createdBy)
            ? authors(one.createdBy)
            : one.createdBy,
          at: one.createdAt,
          body:
            one.body.kind === "role-link"
              ? roleBody(one.body.roleLink)
              : {
                  kind: "text",
                  text: ok?.text ?? laid[at].text,
                  choices: ok ? ok.choices : laid[at].choices,
                },
        };
      }),
      // A divided name the rule already writes stays one it can show.
      names: {
        ...names,
        actions: [
          ...names.actions,
          ...DIVIDED_ACTIONS.filter((action) =>
            texts.some((text) => actionsNamed(text).includes(action)),
          ),
        ],
      },
      mayWrite:
        policy.managedBy === undefined &&
        may.get(WRITE_ACTION[policy.kind].write) !== "denied",
    };
  });
}

/** What a write record says was done, where it is one known here. */
function didOf(record: AuditRecord): RuleDid | undefined {
  const { outcome, versionFrom, versionTo, nameFrom, nameTo } = record;
  switch (outcome) {
    case "created":
      return { kind: "created" };
    case "version-added":
      return { kind: "versionAdded", version: versionTo };
    case "activated":
    case "rolled-back":
      return {
        kind: "used",
        version: versionTo,
        from:
          versionFrom > 0 && versionFrom !== versionTo
            ? versionFrom
            : undefined,
      };
    case "deactivated":
      return { kind: "stopped" };
    case "renamed":
      return { kind: "renamed", from: nameFrom, to: nameTo };
    case "removed":
      return { kind: "removed" };
    default:
      return undefined;
  }
}

/**
 * What was done to one rule, a page at a time, newest first; `page` is
 * empty for the first. Null for a caller who may not read the audit.
 */
export async function readRuleHistory(
  org: string,
  rule: string,
  page: string,
): Promise<PermissionAnswer<RuleHistory | null>> {
  return answer(async () => {
    const [read, members, locale] = await Promise.all([
      listAuditRecords(org, page || undefined, rule),
      lookupOrgMembers(org),
      readLocale(),
    ]);
    if (read.status === "forbidden") return null;
    if (read.status !== "ok") throw new UnreadError(read.status);
    const people = personNames(translator(locale), members);
    return {
      items: read.data.records.flatMap((record) => {
        const did = record.kind === "write" ? didOf(record) : undefined;
        if (!did) return [];
        const by = isPerson(record.subject)
          ? people(record.subject)
          : record.subject
            ? slugFromGrn(record.subject)
            : "garam";
        return [{ id: String(record.id), at: record.firstAt, by, did }];
      }),
      next: read.data.nextPageToken,
    };
  });
}

export async function removeRule(
  org: string,
  rule: string,
): Promise<PermissionAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(policyPath(org, rule), z.unknown(), {
      method: "DELETE",
    });
    changed(org);
    return null;
  });
}

export async function activateRule(
  org: string,
  rule: string,
): Promise<PermissionAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${policyPath(org, rule)}/activate`,
      z.unknown(),
      post(),
    );
    changed(org);
    return null;
  });
}

export async function makeRuleVersionCurrent(
  org: string,
  rule: string,
  version: number,
): Promise<PermissionAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${policyPath(org, rule)}/rollback`,
      z.unknown(),
      post({ version } satisfies Schemas["PolicyRollback"]),
    );
    changed(org);
    return null;
  });
}

/** Stops using a rule, which is a draft again and decides nothing. */
export async function stopRule(
  org: string,
  rule: string,
): Promise<PermissionAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${policyPath(org, rule)}/deactivate`,
      z.unknown(),
      post(),
    );
    changed(org);
    return null;
  });
}

/** Gives a rule another name; what it decides stays. */
export async function renameRule(
  org: string,
  rule: string,
  name: string,
): Promise<PermissionAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(policyPath(org, rule), z.unknown(), {
      method: "PATCH",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ name } satisfies Schemas["IamPolicyRename"]),
    });
    changed(org);
    return null;
  });
}

/** Creates a rule, which is stored as a draft and decides nothing. */
export async function createRule(
  org: string,
  draft: { name: string; effect: Effect; text: string },
): Promise<PermissionAnswer<{ id: string }>> {
  return answer(async () => {
    const created = await garamFetchAuthenticated(
      policiesPath(org),
      z.object({ id: z.string().min(1) }),
      post({
        name: draft.name,
        body: { kind: KIND_OF[draft.effect], text: draft.text },
      } satisfies Schemas["IamPolicyCreate"]),
    );
    changed(org);
    return { id: created.id };
  });
}

/** Stores a version, which decides nothing until it is put in use. */
export async function saveRuleVersion(
  org: string,
  rule: string,
  draft: { effect: Effect; text: string },
): Promise<PermissionAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${policyPath(org, rule)}/versions`,
      z.object({ version: z.number().int().min(1) }),
      post({
        body: { kind: KIND_OF[draft.effect], text: draft.text },
      } satisfies Schemas["IamPolicyVersionCreate"]),
    );
    changed(org);
    return null;
  });
}
