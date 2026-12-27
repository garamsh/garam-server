"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import type { EditorNames } from "@garam/design/permissions/model.ts";
import type {
  Effect,
  Rule,
  RuleBody,
  RuleDetail,
} from "@garam/design/permissions/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import { garamFetchAuthenticated } from "@/lib/garam";
import { parseGrn, slugFromGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey, type Translate } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { isPerson, personNames } from "../person-name";
import { checkPolicy } from "./check-policy";
import { layOutPolicies } from "./lay-out-policies";
import { getOrg, lookupGroups, lookupOrgMembers, orgPath } from "./orgs";
import {
  answer,
  UnreadError,
  type PermissionAnswer,
} from "./permission-answer";
import { creatableKinds, WRITE_ACTION } from "./policy-actions";
import { orgBots, readPolicyNames } from "./policy-names";
import {
  getIamPolicy,
  listIamPolicies,
  type IamPolicy,
  type IamPolicyBody,
  type IamPolicyKind,
} from "./policies";

export type { PermissionAnswer };

type Schemas = components["schemas"];

// More stored versions than this are compared as they were written: each
// one laid out is a check, and a person has sixty a minute (ADR-0438).
const MOST_LAID_OUT = 10;

const KIND_OF = { allow: "permit", block: "guardrail" } as const;

const isBot = (grn: string) => parseGrn(grn)?.serviceType === "bot";
const isTeam = (grn: string) => parseGrn(grn)?.serviceType === "group";

const effectOf = (kind: IamPolicyKind): Effect =>
  kind === "guardrail" ? "block" : "allow";

const ROLE_WORDS: Record<string, MessageKey> = {
  owner: "permissions.link.role.owner",
  admin: "permissions.link.role.admin",
  member: "permissions.link.role.member",
  worker: "permissions.link.role.worker",
};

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

/** What names the people and things a list of rules is about. */
interface Named {
  /** A person, a former member included (garam ADR-0420). */
  person: (grn: string) => string;
  /** A bot or a team, by its own name. */
  thing: (grn: string) => string;
  t: Translate;
}

/**
 * A member's or a bot's role is named for who holds it, and a bot's
 * ownership for the bot; the platform's own name says neither. Any
 * other rule keeps its name.
 */
function ruleName(policy: IamPolicy, { person, thing, t }: Named) {
  const link =
    (policy.managedBy === "members" || policy.managedBy === "bots") &&
    policy.body?.kind === "role-link"
      ? policy.body.roleLink
      : undefined;
  if (!link) return policy.name;
  const nameOf = (grn: string) => (isPerson(grn) ? person(grn) : thing(grn));
  return link.role === "owner" && isBot(link.resource)
    ? t("permissions.link.name.owner", { name: nameOf(link.resource) })
    : t("permissions.link.name.role", { name: nameOf(link.principal) });
}

function ruleOf(
  policy: IamPolicy,
  may: Awaited<ReturnType<typeof writes>>,
  named: Named,
): Rule {
  return {
    id: policy.id,
    name: ruleName(policy, named),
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

/** The names of the role links among `policies`. */
async function namedIn(
  t: Translate,
  org: string,
  members: Awaited<ReturnType<typeof lookupOrgMembers>>,
  policies: IamPolicy[],
): Promise<Named> {
  const links = policies.flatMap((policy) =>
    policy.body?.kind === "role-link" ? [policy.body.roleLink] : [],
  );
  const held = links.flatMap((link) => [link.principal, link.resource]);
  // Each is read only where a link names one.
  const [bots, teams] = await Promise.all([
    held.some(isBot) ? orgBots(org) : undefined,
    links.some((link) => isTeam(link.principal))
      ? lookupGroups(org)
      : undefined,
  ]);
  const things = new Map(
    [...(bots?.bots ?? []), ...(teams?.status === "ok" ? teams.data : [])].map(
      (one) => [one.grn, one.name],
    ),
  );
  return {
    t,
    person: personNames(t, members),
    thing: (grn) => things.get(grn) ?? slugFromGrn(grn),
  };
}

async function organization(org: string) {
  const found = await getOrg(org);
  if (found.status !== "ok") throw new UnreadError(found.status);
  return found.data;
}

export async function readRules(
  org: string,
): Promise<PermissionAnswer<{ items: Rule[]; mayCreate: boolean }>> {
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
        : texts;

    const authors = personNames(t, members);
    return {
      rule: ruleOf(
        { ...policy, body: current },
        may,
        await namedIn(t, org, members, [{ ...policy, body: current }]),
      ),
      current: policy.defaultVersion,
      versions: versions.map((one, at) => {
        const inUse = one.version === policy.defaultVersion;
        const ok = inUse && checked?.status === "ok" ? checked : undefined;
        return {
          version: one.version,
          author: isPerson(one.createdBy)
            ? authors(one.createdBy)
            : one.createdBy,
          body:
            one.body.kind === "role-link"
              ? roleBody(one.body.roleLink)
              : {
                  kind: "text",
                  text: ok?.text ?? laid[at],
                  choices: ok?.choices,
                },
        };
      }),
      names,
      mayWrite:
        policy.managedBy === undefined &&
        may.get(WRITE_ACTION[policy.kind].write) !== "denied",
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
