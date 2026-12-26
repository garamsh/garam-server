// The choices a permit or guardrail is shown as, and what a person's
// edits of them may send. The policy service alone reads and writes the
// text (ADR-0438): nothing here reads Cedar.
import type { components } from "@garam/platform-sdk-ts/api";

export type Choices = components["schemas"]["IamPolicyChoices"];
export type Target = components["schemas"]["IamPolicyTarget"];
export type Condition = components["schemas"]["IamPolicyCondition"];
export type Problem = components["schemas"]["IamPolicyProblem"];
export type PolicyDraft = { text: string } | { choices: Choices };

/** What one check answers. */
export type CheckOutcome =
  | {
      status: "ok";
      problems: Problem[];
      choices?: Choices;
      text?: string;
    }
  /** Past the minute's bound; asked again a little later. */
  | { status: "busy" }
  /** The check could not be made, which refuses nothing. */
  | { status: "failed" };

/** A thing of the organization, by the name a person knows it. */
export interface Named {
  grn: string;
  name: string;
}

export interface EditorNames {
  org: Named;
  members: readonly Named[];
  teams: readonly Named[];
  bots: readonly Named[];
  projects: readonly Named[];
  /** Installed connectors, by the name of the app installed. */
  installations: readonly Named[];
  operators: readonly Named[];
  /** The clusters of the installed connectors. */
  clusters: readonly Named[];
  /** The catalogue's action names, as `iam:org.read`. */
  actions: readonly string[];
  /** Each of those actions with who may do it and to what. */
  catalogue: readonly CatalogueAction[];
}

export interface CatalogueAction {
  name: string;
  principals: readonly string[];
  resources: readonly string[];
}

/** The lists whose empty form opens the policy to all. */
export type OpenPart = "who" | "actions" | "where";

/**
 * Choices a person is editing. A part in `emptied` had its last item
 * taken away, which must not read as "all": nothing is sent or saved
 * until it holds an item again.
 */
export interface Picking {
  choices: Choices;
  emptied: ReadonlySet<OpenPart>;
  /**
   * The empty parts of a new policy nobody has touched yet, which are
   * not called out until a save is asked for.
   */
  untouched?: ReadonlySet<OpenPart>;
}

const orgMembers = (org: string) => ({ type: "Iam::OrgMembers", grn: org });

/** Where a new policy starts: nobody and nothing until picked. */
export function newPicking(org: string): Picking {
  return {
    choices: {
      who: [],
      actions: [],
      where: [{ within: { type: "Iam::Org", grn: org } }],
      when: [],
    },
    emptied: new Set<OpenPart>(["who", "actions"]),
    untouched: new Set<OpenPart>(["who", "actions"]),
  };
}

export function targetKey(target: Target): string {
  return [
    target.kind ?? "",
    target.entity?.type ?? "",
    target.entity?.grn ?? "",
    target.within?.type ?? "",
    target.within?.grn ?? "",
  ].join("\n");
}

export function addItem<P extends OpenPart>(
  picking: Picking,
  part: P,
  item: Choices[P][number],
): Picking {
  const emptied = new Set(picking.emptied);
  emptied.delete(part);
  const untouched = new Set(picking.untouched);
  untouched.delete(part);
  return {
    choices: {
      ...picking.choices,
      [part]: [...picking.choices[part], item],
    },
    emptied,
    untouched,
  };
}

export function removeItem(
  picking: Picking,
  part: OpenPart,
  index: number,
): Picking {
  const left = picking.choices[part].filter((_, at) => at !== index);
  return {
    ...picking,
    choices: { ...picking.choices, [part]: left },
    emptied:
      left.length === 0 ? new Set([...picking.emptied, part]) : picking.emptied,
  };
}

export function withConditions(picking: Picking, when: Condition[]): Picking {
  return { ...picking, choices: { ...picking.choices, when } };
}

export interface Option {
  target: Target;
  /** The name of the thing, or nothing for a whole kind. */
  name?: string;
  group: "all" | "people" | "teams" | "bots" | "projects";
}

export function whoOptions(names: EditorNames): Option[] {
  const members = orgMembers(names.org.grn);
  return [
    { group: "all", target: { kind: "Iam::User", within: members } },
    { group: "all", target: { kind: "Iam::Bot", within: members } },
    ...names.members.map((one): Option => ({
      group: "people",
      name: one.name,
      target: { entity: { type: "Iam::User", grn: one.grn } },
    })),
    ...names.teams.map((one): Option => ({
      group: "teams",
      name: one.name,
      target: { within: { type: "Iam::Team", grn: one.grn } },
    })),
    ...names.bots.map((one): Option => ({
      group: "bots",
      name: one.name,
      target: { entity: { type: "Iam::Bot", grn: one.grn } },
    })),
  ];
}

export function whereOptions(names: EditorNames): Option[] {
  return [
    {
      group: "all",
      target: { within: { type: "Iam::Org", grn: names.org.grn } },
    },
    ...names.teams.map((one): Option => ({
      group: "teams",
      name: one.name,
      target: { within: { type: "Iam::Team", grn: one.grn } },
    })),
    ...names.projects.map((one): Option => ({
      group: "projects",
      name: one.name,
      target: { within: { type: "Iam::Project", grn: one.grn } },
    })),
    ...names.bots.map((one): Option => ({
      group: "bots",
      name: one.name,
      target: { entity: { type: "Iam::Bot", grn: one.grn } },
    })),
  ];
}

/** The headings actions are listed under, in the order listed. */
export const ACTION_GROUPS = [
  "document",
  "bot",
  "team",
  "org",
  "policy",
  "repo",
  "project",
  "message",
  "connector",
  "cluster",
  "operator",
  "work",
  "record",
  "sandbox",
  "other",
] as const;

export type ActionGroup = (typeof ACTION_GROUPS)[number];

const GROUP_OF: Record<string, ActionGroup> = {
  document: "document",
  bot: "bot",
  "bot-template": "bot",
  "execution-profile": "bot",
  group: "team",
  org: "org",
  policy: "policy",
  permit: "policy",
  project: "project",
  chat: "message",
  message: "message",
  mail: "message",
  app: "connector",
  installation: "connector",
  instance: "cluster",
  operator: "operator",
  work: "work",
  product: "work",
  audit: "record",
  event: "record",
  presence: "record",
};

export function actionGroup(action: string): ActionGroup {
  const [service, rest = ""] = action.split(":");
  if (service === "codehub") return "repo";
  if (service === "sandbox") return "sandbox";
  return GROUP_OF[rest.split(".")[0]] ?? "other";
}

/** By heading, and under one heading what deletes comes last. */
export function orderActions(actions: readonly string[]): string[] {
  const rank = (action: string) =>
    ACTION_GROUPS.indexOf(actionGroup(action)) * 2 +
    (action.endsWith(".delete") ? 1 : 0);
  return [...actions].sort((a, b) => rank(a) - rank(b));
}

/** The context keys an action's question carries, which `when` compares. */
export const CONTEXT_KEYS = {
  "iam:bot.tool-call": "tool",
  "iam:bot.site-reach": "site",
  "iam:bot.secret-use": "secret",
} as const;

/**
 * The actions a person takes only as the owner a bot acts for, so that
 * a trial asks them of a bot. The system policy
 * `user-acts-through-a-bot` names them, and a test holds this to it.
 */
export const THROUGH_A_BOT: readonly string[] = [
  "iam:message.send",
  "iam:bot.tool-call",
  "iam:bot.site-reach",
  "iam:bot.secret-use",
];

/** The keys a condition may be added on, for the actions chosen. */
export function contextKeys(actions: readonly string[]): string[] {
  const known: Record<string, string> = CONTEXT_KEYS;
  const chosen =
    actions.length === 0 ? Object.keys(known) : actions.filter((a) => known[a]);
  return [...new Set(chosen.map((a) => known[a]))];
}
