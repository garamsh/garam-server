import { slugFromGrn, parseGrn } from "@/lib/grn";
import type { MessageKey, Translate } from "@/lib/messages";

import { isPerson, personNames } from "../person-name";
import { lookupApps } from "./apps";
import {
  lookupCoworkFilePages,
  lookupCoworkPageTree,
  lookupCoworkRootPages,
} from "./cowork";
import { getOrg, lookupGroups, lookupOrgMembers, lookupProjects } from "./orgs";
import type { IamPolicy } from "./policies";
import { orgBots } from "./policy-names";

// The app that runs an organization's bots on its clusters.
const CLUSTER_PROGRAM = "garam-bot-connector";

export const ROLE_WORDS: Record<string, MessageKey> = {
  owner: "permissions.link.role.owner",
  admin: "permissions.link.role.admin",
  member: "permissions.link.role.member",
  worker: "permissions.link.role.worker",
};

// What the platform calls the rules it writes on a document, by how each
// begins, and what the screen calls them: of one document, and where
// the list does not say which.
const DOCUMENT_WORDS: [string, MessageKey, MessageKey][] = [
  [
    "document page ",
    "permissions.link.name.shareOf",
    "permissions.link.name.documentShare",
  ],
  [
    "document folder ",
    "permissions.link.name.folderOf",
    "permissions.link.name.folderShare",
  ],
  [
    "document listed only",
    "permissions.link.name.listedOf",
    "permissions.link.name.documentListed",
  ],
  [
    "document bot home",
    "permissions.link.name.botOf",
    "permissions.link.name.documentBot",
  ],
];

// The rule every member's documents start from.
const MEMBER_DEFAULT = "document default ";

// A grant of an install is stored as `<app slug> <action>`.
const GRANT = /^(\S+) ([a-z-]+:\S+)$/;

// The things a rule's text names, and the actions it names.
const TEXT_GRN = /"(grn:[^"\\]+)"/g;
const TEXT_ACTION = /\b(\w+)::Action::"([^"\\]+)"/g;

/** What names the people and things a list of rules is about. */
export interface Named {
  /** A person, a former member included (garam ADR-0420). */
  person: (grn: string) => string;
  /** A bot, team, project, organization or app, where one is known. */
  thing: (grn: string) => string | undefined;
  app: (slug: string) => string;
  /** A document's title, where the caller may read the document. */
  title: (grn: string) => string | undefined;
  t: Translate;
}

const isBot = (grn: string) => parseGrn(grn)?.serviceType === "bot";

const isDocument = (grn: string) => parseGrn(grn)?.serviceType === "document";

const textOf = (policy: IamPolicy) =>
  policy.body && policy.body.kind !== "role-link" ? policy.body.text : "";

const linkOf = (policy: IamPolicy) =>
  policy.body?.kind === "role-link" ? policy.body.roleLink : undefined;

const nameOf = (grn: string, { person, thing }: Named) =>
  isPerson(grn) ? person(grn) : (thing(grn) ?? slugFromGrn(grn));

// The one document a rule is on, where the list says it.
const documentOf = (policy: IamPolicy) =>
  policy.resource && isDocument(policy.resource) ? policy.resource : undefined;

// A document as a rule's name says it.
function documentWord(grn: string, { title, t }: Named) {
  const known = title(grn);
  if (known === undefined) return t("permissions.link.name.unreadable");
  return known === "" ? t("permissions.link.name.untitled") : `'${known}'`;
}

function actionWord(action: string, t: Translate) {
  const key = `permissions.action.${action}`;
  const word = t(key as MessageKey);
  // A key with no word comes back as itself.
  return word === key ? undefined : word;
}

/**
 * A rule a person wrote keeps its name. One the platform wrote is named
 * for what it does: its stored name is the platform's own and is never
 * shown, one not known here included.
 */
export function ruleName(policy: IamPolicy, named: Named): string {
  const { t } = named;
  if (policy.managedBy === undefined) return policy.name;
  const link = linkOf(policy);
  if (link) {
    return link.role === "owner" && isBot(link.resource)
      ? t("permissions.link.name.owner", {
          name: nameOf(link.resource, named),
        })
      : t("permissions.link.name.role", {
          name: nameOf(link.principal, named),
        });
  }
  if (policy.managedBy === "documents") {
    if (policy.name.startsWith(MEMBER_DEFAULT)) {
      return t("permissions.link.name.memberDefault");
    }
    const known = DOCUMENT_WORDS.find(([stored]) =>
      policy.name.startsWith(stored),
    );
    if (known) {
      const [, of, any] = known;
      const document = documentOf(policy);
      return document
        ? t(of, { title: documentWord(document, named) })
        : t(any);
    }
  }
  const grant =
    policy.managedBy === "clusters" ? GRANT.exec(policy.name) : undefined;
  if (grant) {
    const program = named.app(grant[1]);
    const action = actionWord(grant[2], t);
    return action
      ? t("permissions.link.name.grant", { program, action })
      : t("permissions.link.name.grantOther", { program });
  }
  return t("permissions.link.name.automatic");
}

/** Who a rule is about, what they may do and over what. */
export function ruleTerms(policy: IamPolicy, named: Named): string[] {
  const link = linkOf(policy);
  if (link) {
    return [
      nameOf(link.principal, named),
      nameOf(link.resource, named),
      Object.hasOwn(ROLE_WORDS, link.role)
        ? named.t(ROLE_WORDS[link.role])
        : link.role,
    ];
  }
  const text = textOf(policy);
  const document = documentOf(policy);
  const things = [
    ...(document ? [named.title(document)] : []),
    ...[...text.matchAll(TEXT_GRN)].map(([, grn]) =>
      isPerson(grn) ? named.person(grn) : named.thing(grn),
    ),
  ];
  const actions = [...text.matchAll(TEXT_ACTION)].map(([, namespace, id]) =>
    actionWord(`${namespace.toLowerCase()}:${id}`, named.t),
  );
  return [...new Set([...things, ...actions])].filter(
    (term): term is string => !!term,
  );
}

/** The names `policies` call for; each list is read only where one does. */
export async function namedIn(
  t: Translate,
  org: string,
  members: Awaited<ReturnType<typeof lookupOrgMembers>>,
  policies: IamPolicy[],
): Promise<Named> {
  const held = policies.flatMap((policy) => {
    const link = linkOf(policy);
    return link
      ? [link.principal, link.resource]
      : [...textOf(policy).matchAll(TEXT_GRN)].map(([, grn]) => grn);
  });
  const types = new Set(held.map((grn) => parseGrn(grn)?.serviceType));
  const documents =
    held.some(isDocument) || policies.some((policy) => documentOf(policy));
  const granted = policies.some((policy) => policy.managedBy === "clusters");
  const [organization, bots, teams, projects, apps] = await Promise.all([
    types.has("org") ? getOrg(org) : undefined,
    types.has("bot") ? orgBots(org) : undefined,
    types.has("group") ? lookupGroups(org) : undefined,
    types.has("project") ? lookupProjects(org) : undefined,
    granted || types.has("installation") ? lookupApps(org) : undefined,
  ]);
  const listed = <T>(found: { status: string; data?: T[] } | undefined) =>
    found?.status === "ok" ? (found.data ?? []) : [];
  // The pages of the tree, those at the top with the bots' memory, and
  // the files, which the tree leaves out.
  const pages = documents
    ? await Promise.all([
        lookupCoworkPageTree(org),
        lookupCoworkRootPages(org),
        lookupCoworkFilePages(org),
      ])
    : [];
  const titles = new Map(
    pages.flatMap((found) =>
      found.status === "ok"
        ? found.data.pages.map((page) => [page.id, page.title] as const)
        : [],
    ),
  );
  const things = new Map(
    [
      ...(organization?.status === "ok" ? [organization.data] : []),
      ...(bots?.bots ?? []),
      ...listed(teams),
      ...listed(projects),
    ].map((one) => [one.grn, one.name]),
  );
  const appNames = new Map(
    listed(apps).map((app) => [slugFromGrn(app.grn), app.name]),
  );
  const app = (slug: string) =>
    slug === CLUSTER_PROGRAM
      ? t("permissions.link.name.clusterProgram")
      : (appNames.get(slug) ?? t("permissions.link.name.anApp"));
  return {
    t,
    app,
    person: personNames(t, members),
    title: (grn) => {
      const parsed = parseGrn(grn);
      return parsed ? titles.get(parsed.identifier) : undefined;
    },
    thing: (grn) => {
      const parsed = parseGrn(grn);
      return parsed?.serviceType === "installation"
        ? app(parsed.identifier)
        : things.get(grn);
    },
  };
}
