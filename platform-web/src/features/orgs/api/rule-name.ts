import type { EditorNames, Target } from "@garam/design/permissions/model.ts";
import type { RuleSays } from "@garam/design/permissions/port.ts";

import { slugFromGrn, parseGrn } from "@/lib/grn";
import type { MessageKey, Translate } from "@/lib/messages";
import { actionsNamed } from "@/lib/policy-text";

import { isPerson, personNames } from "../person-name";
import { lookupApps } from "./apps";
import {
  lookupCoworkFilePages,
  lookupCoworkPageTree,
  lookupCoworkRootPages,
} from "./cowork";
import {
  getOrg,
  lookupGroups,
  lookupOperators,
  lookupOrgMembers,
  lookupProjects,
} from "./orgs";
import type { IamPolicy } from "./policies";
import { connectors, orgBots } from "./policy-names";

// The app that runs an organization's bots on its clusters.
const CLUSTER_PROGRAM = "garam-bot-connector";

export const ROLE_WORDS: Record<string, MessageKey> = {
  owner: "permissions.link.role.owner",
  admin: "permissions.link.role.admin",
  member: "permissions.link.role.member",
  worker: "permissions.link.role.worker",
};

// What the platform calls the rules it writes on a document, by how each
// begins (ADR-0373), and what the screen calls them: of one document, and
// where the list does not say which. A share of a page alone is a share.
const SHARES = ["document share ", "document page "];
const DOCUMENT_WORDS: [string, MessageKey, MessageKey][] = [
  ...SHARES.map((stored): [string, MessageKey, MessageKey] => [
    stored,
    "permissions.link.name.shareOf",
    "permissions.link.name.documentShare",
  ]),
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
// The rule that lets who wrote a document keep it.
const AUTHOR = "document author";

// A grant of an install is stored as `<app slug> <action>`.
const GRANT = /^(\S+) ([a-z-]+:\S+)$/;

// The things a rule's text names.
const TEXT_GRN = /"(grn:[^"\\]+)"/g;

/** What names the people and things a list of rules is about. */
export interface Named {
  /** A person, a former member included (garam ADR-0420). */
  person: (grn: string) => string;
  /** A bot, team, project, organization or app, where one is known. */
  thing: (grn: string) => string | undefined;
  app: (slug: string) => string;
  /** A document's title, where the caller may read the document. */
  title: (grn: string) => string | undefined;
  /** Whether that document is a folder (ADR-0439). */
  folder: (grn: string) => boolean;
  /** What a rule's choices are said in: what the rules name, no more. */
  names: EditorNames | undefined;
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
    if (policy.name === AUTHOR) return t("permissions.link.name.author");
    const known = DOCUMENT_WORDS.find(([stored]) =>
      policy.name.startsWith(stored),
    );
    if (known) {
      const [, of, any] = known;
      const document = documentOf(policy);
      if (!document) return t(any);
      const word =
        of === "permissions.link.name.shareOf" && named.folder(document)
          ? "permissions.link.name.folderOf"
          : of;
      return t(word, { title: documentWord(document, named) });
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

function roleSays(
  link: NonNullable<ReturnType<typeof linkOf>>,
  named: Named,
): RuleSays {
  const { t, names } = named;
  const owned = link.role === "owner" && isBot(link.resource);
  const resource = nameOf(link.resource, named);
  const word = owned
    ? t("permissions.link.role.botOwner")
    : Object.hasOwn(ROLE_WORDS, link.role)
      ? t(ROLE_WORDS[link.role])
      : link.role;
  return {
    kind: "role",
    subject: nameOf(link.principal, named),
    role: word,
    over:
      link.resource === names?.org.grn
        ? t("permissions.rules.whole", { name: resource })
        : resource,
  };
}

// What a sharing setting's rule covers, for one choices cannot say
// (ADR-0464). A kind or an action not known here is left to be said as a
// rule written as code, rather than half said.
function documentSays(policy: IamPolicy, named: Named): RuleSays | undefined {
  const { t } = named;
  const rule = policy.documentRule;
  const document = documentOf(policy);
  if (!rule || !document) return undefined;
  const words = rule.actions.flatMap(
    (action) => actionWord(`iam:${action}`, t) ?? [],
  );
  if (words.length === 0 || words.length < rule.actions.length) {
    return undefined;
  }
  const names = rule.principals.map((grn) => nameOf(grn, named)).join(", ");
  const title = named.title(document);
  const whole = title || documentWord(document, named);
  const every = t("permissions.rules.anything");
  switch (rule.kind) {
    case "page-share":
      return {
        kind: "role",
        subject: names,
        role:
          words.length <= 2
            ? words.join(", ")
            : t("permissions.rules.more", {
                first: words[0],
                count: String(words.length - 1),
              }),
        over: t("permissions.link.document.pageOnly", {
          title: documentWord(document, named),
        }),
      };
    case "listed-only":
      return {
        kind: "role",
        subject: t("permissions.link.document.unlisted"),
        role: every,
        over: whole,
      };
    case "bot-home":
      return {
        kind: "role",
        subject: t("permissions.link.document.othersThan", { names }),
        role: every,
        over: whole,
      };
    default:
      return undefined;
  }
}

/** What a rule's text names, for a text the choices cannot say. */
function textTerms(text: string, resource: string[], named: Named): string[] {
  const things = [
    ...resource.map(named.title),
    ...[...text.matchAll(TEXT_GRN)].map(([, grn]) =>
      isPerson(grn) ? named.person(grn) : named.thing(grn),
    ),
  ];
  const actions = actionsNamed(text).map((id) => actionWord(id, named.t));
  return [...new Set([...things, ...actions])].filter(
    (term): term is string => !!term,
  );
}

/**
 * Who a rule is about, what they may do and over what. A rule the list
 * gives neither choices nor a text for is said as one written as code,
 * since blank columns would not say what kind of rule it is.
 */
export function ruleSays(policy: IamPolicy, named: Named): RuleSays {
  const link = linkOf(policy);
  if (link) return roleSays(link, named);
  if (policy.choices) {
    const { who, where } = policy.choices;
    return {
      kind: "choices",
      choices: {
        ...policy.choices,
        who: who.map(byName),
        where: where.map(byName),
      },
    };
  }
  const said = documentSays(policy, named);
  if (said) return said;
  const document = documentOf(policy);
  return {
    kind: "code",
    terms: textTerms(textOf(policy), document ? [document] : [], named),
  };
}

// A share is written over what is within a document or to what is within
// a team; a list's cell says the document or the team by name alone.
function byName(target: Target): Target {
  const { within, kind } = target;
  return within &&
    !kind &&
    (within.type === "Iam::Document" || within.type === "Iam::Team")
    ? { entity: within }
    : target;
}

const targetsOf = ({ choices }: IamPolicy): Target[] =>
  choices ? [...choices.who, ...choices.where] : [];

/** The names `policies` call for; each list is read only where one does. */
export async function namedIn(
  t: Translate,
  org: string,
  members: Awaited<ReturnType<typeof lookupOrgMembers>>,
  policies: IamPolicy[],
): Promise<Named> {
  const held = policies.flatMap((policy) => {
    const link = linkOf(policy);
    return [
      ...(link
        ? [link.principal, link.resource]
        : [...textOf(policy).matchAll(TEXT_GRN)].map(([, grn]) => grn)),
      ...(policy.documentRule?.principals ?? []),
      ...targetsOf(policy).flatMap(
        (target) => target.entity?.grn ?? target.within?.grn ?? [],
      ),
    ];
  });
  const types = new Set(held.map((grn) => parseGrn(grn)?.serviceType));
  const documents =
    held.some(isDocument) || policies.some((policy) => documentOf(policy));
  const granted = policies.some((policy) => policy.managedBy === "clusters");
  const [organization, bots, teams, projects, apps, operators, clusters] =
    await Promise.all([
      // Choices name the organization the whole of which they are over.
      types.has("org") || policies.some((policy) => policy.choices)
        ? getOrg(org)
        : undefined,
      types.has("bot") ? orgBots(org) : undefined,
      types.has("group") ? lookupGroups(org) : undefined,
      types.has("project") ? lookupProjects(org) : undefined,
      granted || types.has("installation") ? lookupApps(org) : undefined,
      types.has("operator") ? lookupOperators(org) : undefined,
      types.has("instance") ? connectors(org) : undefined,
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
  const read = new Map(
    pages.flatMap((found) =>
      found.status === "ok"
        ? found.data.pages.map((page) => [page.id, page] as const)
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
  const person = personNames(t, members);
  const title = (grn: string) => {
    const parsed = parseGrn(grn);
    return parsed ? read.get(parsed.identifier)?.title : undefined;
  };
  const folder = (grn: string) => {
    const parsed = parseGrn(grn);
    return parsed ? read.get(parsed.identifier)?.sheet.folder === true : false;
  };
  const thing = (grn: string) => {
    const parsed = parseGrn(grn);
    return parsed?.serviceType === "installation"
      ? app(parsed.identifier)
      : things.get(grn);
  };
  // Each held thing of a kind once, by the name it is said by.
  const each = (type: string, name: (grn: string) => string | undefined) =>
    [...new Set(held)].flatMap((grn) => {
      if (parseGrn(grn)?.serviceType !== type) return [];
      const said = name(grn);
      return said === undefined ? [] : [{ grn, name: said }];
    });
  const names =
    organization?.status === "ok"
      ? {
          org: {
            grn: organization.data.grn,
            name: organization.data.name,
          },
          members: each("user", person),
          teams: each("group", thing),
          bots: each("bot", thing),
          projects: each("project", thing),
          installations: each("installation", thing),
          operators: listed(operators),
          clusters: clusters?.clusters ?? [],
          documents: each("document", (grn) => {
            const known = title(grn);
            if (known === undefined) {
              return t("permissions.link.name.unreadable");
            }
            return known === "" ? t("permissions.link.name.untitled") : known;
          }),
          actions: [],
          catalogue: [],
        }
      : undefined;
  return { t, app, person, title, folder, thing, names };
}
