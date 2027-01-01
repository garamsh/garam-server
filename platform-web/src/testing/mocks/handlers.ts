import { HttpResponse, http, type JsonBodyType } from "msw";
import { z } from "zod";

import { parseGrn } from "@/lib/grn";
import type { PermissionExplanation } from "@/lib/permission-explanation";
import type { components } from "@garam/platform-sdk-ts/api";
import type { Session, User } from "@/features/auth";
import type {
  Agent,
  App,
  Group,
  GroupMember,
  InvitationPreview,
  Installation,
  Instance,
  InstanceKey,
  AuditRecord,
  AuditRecordPage,
  Member,
  Operator,
  OperatorKey,
  OrgDeletionPreview,
  Organization,
  IamPolicy,
  IamPolicyDetail,
  Project,
} from "@/features/orgs";
import { problem } from "@/testing/mocks/problem";
import { coworkPage } from "./cowork";

type OrgSearch = components["schemas"]["OrgSearch"];
type FoundKind = components["schemas"]["FoundKind"]["kind"];

/** The backend base URL the tests run the server-side client against. */
export const API_URL = "http://localhost:8080";

/** The signed-in user every test runs as. */
export const alice: User = {
  grn: "grn:root/iam/user/alice",
  nickname: "Alice",
};

/** The one organization the fixtures place Alice in. */
export const acme: Organization = {
  grn: "grn:root/iam/org/acme",
  name: "Acme",
  createdAt: "2026-01-02T03:04:05Z",
};

/** The single group Acme holds. */
export const engineering: Group = {
  grn: "grn:acme/iam/group/eng",
  name: "Engineering",
  orgGrn: acme.grn,
  parent: null,
  path: [],
  roles: ["member"],
  grants: [],
};

/** The single project Acme owns. */
export const frontend: Project = {
  grn: "grn:acme/iam/project/frontend",
  name: "Frontend",
  orgGrn: acme.grn,
  roles: [],
};

/**
 * The single operator Acme has registered. Its name differs from its
 * identifier, so a page showing one where the other belongs is caught.
 */
export const fieldOne: Operator = {
  grn: "grn:acme/iam/operator/field-one",
  name: "Field cluster one",
  description: "Runs the batch agents.",
  orgGrn: acme.grn,
  registeredBy: alice.grn,
  createdAt: "2026-01-02T03:04:05Z",
};

/**
 * The one key `fieldOne` holds: active and already used to sign in, so
 * a page reading it has a live key with a last exchange to show.
 */
export const fieldOneKey: OperatorKey = {
  kid: "Xq3vNw2dZr5gP0tB8mKcYh7LfA1uJe9sRiOoVnT4Wy6",
  algorithm: "RS256",
  state: "active",
  issuedAt: "2026-10-01T09:00:00Z",
  lastExchangedAt: "2026-10-14T08:30:00Z",
};

/**
 * The seeded app (ADR-0192) as the registry serves it: it requests no
 * action and runs many instances, so a page reading it shows an app
 * whose install writes nothing.
 */
export const botConnector: App = {
  grn: "grn:root/iam/app/garam-bot-connector",
  slug: "garam-bot-connector",
  name: "Bot connector",
  description: "Connects a bot runtime to garam.",
  visibility: "public",
  requestedActions: [],
  requestsBotHosting: false,
  instances: "many",
  delivery: "pull",
};

/**
 * An app that requests actions, so a page reading it has permits to
 * show before an install. Not installed in Acme.
 */
export const deployHelper: App = {
  grn: "grn:acme/iam/app/deploy-helper",
  slug: "deploy-helper",
  name: "Deploy helper",
  description: "Rolls a service out.",
  visibility: "private",
  requestedActions: ["iam:project.read", "iam:bot.read"],
  requestsBotHosting: true,
  instances: "one",
  delivery: "pull",
};

/** Acme's installation of `botConnector`, over the whole organization. */
export const botConnectorInstallation: Installation = {
  grn: "grn:acme/iam/installation/garam-bot-connector",
  orgGrn: acme.grn,
  appGrn: botConnector.grn,
  incarnation: "1",
  acceptedActions: [],
  botHosting: false,
  projects: [],
  createdBy: alice.grn,
  createdAt: "2026-11-02T08:00:00Z",
};

/** The one instance of Acme's installation, with a kind garam never reads. */
export const fieldBot: Instance = {
  grn: "grn:acme/iam/instance/i-1a2b3c",
  installationGrn: botConnectorInstallation.grn,
  name: "Field bot",
  description: "Runs in the field cluster.",
  kind: "k8s-deployment",
  orgGrn: acme.grn,
  createdBy: alice.grn,
  createdAt: "2026-11-03T08:00:00Z",
};

/** The one key `fieldBot` holds. */
export const fieldBotKey: InstanceKey = {
  kid: "Zk4wMx3eAs6hQ1uC9nLdXi8MgB2vKf0tSjPpWoU5Yz7",
  state: "active",
  createdAt: "2026-11-03T09:00:00Z",
};

/** The single agent Acme holds. */
export const reportedAgent: Agent = {
  grn: "grn:acme/iam/bot/1c3d5e7f90a2b4c6",
  orgGrn: acme.grn,
  provisioningState: "failed",
  runtimeState: "disconnected",
  createdAt: "2026-01-02T03:04:05Z",
  updatedAt: "2026-01-03T04:05:06Z",
  provisioningSince: "2026-01-02T03:10:00Z",
  runtimeSince: "2026-01-03T04:05:06Z",
  contactPublic: false,
};

/**
 * Alice's membership of Acme, at the role that may invite. `nickname`
 * is her user row's, which is what the members table shows: a fixture
 * without one cannot tell a name from the identifier segment.
 */
export const aliceMembership: Member = {
  userGrn: alice.grn,
  nickname: alice.nickname,
  role: "owner",
  since: "2026-01-02T03:04:05Z",
};

/**
 * Who Engineering holds: Alice and Acme's reported agent, one of each
 * type a team can hold.
 */
export const engineeringMembers: GroupMember[] = [
  { memberGrn: alice.grn },
  { memberGrn: reportedAgent.grn },
];

/** The identifier of `denyDeletes`, as the policy service issues it. */
export const DENY_DELETES_ID = "p-d1e2f3a4b5c6d7e8d1e2f3a4b5c6d7e8";

/** The identifier of `engineeringAdmins`. */
export const ENGINEERING_ADMINS_ID = "p-0a1b2c3d4e5f60710a1b2c3d4e5f6071";

/** An active guardrail of Acme, deciding by its first of two versions. */
export const denyDeletes: IamPolicyDetail = {
  policy: {
    id: DENY_DELETES_ID,
    name: "Deny project deletion",
    kind: "guardrail",
    status: "active",
    defaultVersion: 1,
  },
  versions: [1, 2].map((version) => ({
    version,
    body: {
      kind: "guardrail",
      text: `forbid (principal, action == Action::"${
        version === 1 ? "iam:project.delete" : "iam:project.update"
      }", resource);`,
    },
    createdBy: alice.grn,
  })),
};

const POLICY_GRN = `grn:acme/iam/policy/${DENY_DELETES_ID}`;

/**
 * A write as the policy service records it: its own `platform` service,
 * the writer, the policy as resource and policy id, and the versions its
 * step carries (`policy/crates/grant/tests/write_record.rs`).
 */
function recordedWrite(
  id: number,
  outcome: string,
  action: string,
  versionFrom: number,
  versionTo: number,
): AuditRecord {
  const at = `2026-05-02T09:${String(10 + id).padStart(2, "0")}:00Z`;
  return {
    id,
    kind: "write",
    firstAt: at,
    lastAt: at,
    count: 1,
    service: "platform",
    subject: alice.grn,
    action,
    resource: POLICY_GRN,
    outcome,
    policyIds: [POLICY_GRN],
    versionFrom,
    versionTo,
  };
}

/** A guardrail's creation: its first version, under the create action. */
export const guardrailCreated = recordedWrite(
  1,
  "created",
  "iam:policy.create",
  0,
  1,
);

/** A version appended to a policy: the version, no default moved from. */
export const versionAdded = recordedWrite(
  2,
  "version-added",
  "iam:policy.update",
  0,
  2,
);

/** The default moved from version 2 back to version 1. */
export const rolledBack = recordedWrite(
  3,
  "rolled-back",
  "iam:policy.update",
  2,
  1,
);

/** A policy removed: the record names no version. */
export const policyRemoved = recordedWrite(
  4,
  "removed",
  "iam:policy.delete",
  0,
  0,
);

/** A member's refused delete, collapsed with its repeats. */
export const collapsedDenial: AuditRecord = {
  id: 5,
  kind: "denial",
  firstAt: "2026-05-02T09:00:00Z",
  lastAt: "2026-05-02T09:10:00Z",
  count: 3,
  service: "platform",
  subject: "grn:root/iam/user/bob",
  action: "iam:project.delete",
  resource: "grn:acme/iam/project/frontend",
  outcome: "deny",
  policyIds: [POLICY_GRN],
  versionFrom: 0,
  versionTo: 0,
};

/**
 * The denials of a UTC day the cap stored no row for: it names no
 * service, subject, action, resource or outcome (`policy.proto`).
 */
export const overflowedDay: AuditRecord = {
  id: 6,
  kind: "denial-overflow",
  firstAt: "2026-05-01T00:00:00Z",
  lastAt: "2026-05-01T23:00:00Z",
  count: 40,
  service: "",
  subject: "",
  action: "",
  resource: "",
  outcome: "",
  policyIds: [],
  versionFrom: 0,
  versionTo: 0,
  day: "2026-05-01T00:00:00Z",
};

/** The audit records Acme holds, newest first. */
export const acmeAuditPage: AuditRecordPage = {
  records: [
    overflowedDay,
    collapsedDenial,
    policyRemoved,
    rolledBack,
    versionAdded,
    guardrailCreated,
  ],
};

/** A draft role link: Engineering is admin of the frontend project. */
export const engineeringAdmins: IamPolicyDetail = {
  policy: {
    id: ENGINEERING_ADMINS_ID,
    name: "Engineering admins",
    kind: "role-link",
    status: "draft",
    defaultVersion: 1,
  },
  versions: [
    {
      version: 1,
      body: {
        kind: "role-link",
        roleLink: {
          role: "admin",
          scope: "team-or-project",
          principal: engineering.grn,
          resource: frontend.grn,
        },
      },
      createdBy: alice.grn,
    },
  ],
};

/** Every policy Acme holds, read through the list. */
export const acmePolicies: IamPolicy[] = [denyDeletes, engineeringAdmins].map(
  ({ policy }) => policy,
);

/**
 * A policy of the earlier engine, which the search still finds and the
 * permissions pages no longer open.
 */
const earlierEnginePolicy = {
  grn: "grn:acme/iam/policy/d1e2f3a4b5c6d7e8",
  name: "Deny project deletion",
};

/**
 * A live invitation into Acme, read with the token `secret-token`. Its
 * org name differs from the identifier, so a page addressing the org
 * by the one where the other belongs is caught.
 */
export const acmeInvitation: InvitationPreview = {
  org: "acme",
  orgName: "Acme",
  role: "admin",
  state: "pending",
  expiresAt: "2026-01-09T03:04:05Z",
};

/** What deleting Acme would take: one of most kinds. */
export const acmeDeletionPreview: OrgDeletionPreview = {
  counts: {
    groups: 1,
    projects: 1,
    members: 1,
    invitations: 0,
    policies: 2,
    bots: 1,
    operators: 1,
    documents: 12,
    files: 1,
  },
  apps: [],
  clusters: [],
  ordersKept: 0,
  confirmation: "as-shown",
};

/**
 * Where Alice's roles in Acme come from: her membership alone, which
 * the members fixture gives her.
 */
export const aliceAccess: components["schemas"]["MemberAccess"] = {
  memberGrn: alice.grn,
  entries: [
    {
      resourceGrn: acme.grn,
      resourceName: acme.name,
      role: "owner",
      source: { kind: "membership", grn: acme.grn, name: acme.name },
      standing: "held",
    },
  ],
};

/**
 * Every route the fixtures model: what it answers signed in, and
 * whether the backend guards it. The split is the one
 * `platform/api/openapi.yaml` records — an operation carrying
 * `security: []` answers without a session — and the signed-out
 * fixtures below reproduce it.
 */
/**
 * Alice's sessions: the browser this request was made on, and a CLI
 * she signed in from a laptop (ADR-0120). Newest first, as garam
 * answers them.
 */
export const aliceSessions: Session[] = [
  {
    id: "s-cli",
    kind: "cli",
    name: "alice-laptop",
    createdAt: "2026-10-20T09:00:00Z",
    expiresAt: "2026-11-19T09:00:00Z",
    current: false,
  },
  {
    id: "s-browser",
    kind: "browser",
    createdAt: "2026-10-20T08:00:00Z",
    expiresAt: "2026-10-27T08:00:00Z",
    current: true,
  },
];

const routes: { path: string; guarded: boolean; body: JsonBodyType }[] = [
  { path: "/me", guarded: true, body: alice },
  { path: "/me/sessions", guarded: true, body: aliceSessions },
  {
    path: "/me/sign-ins",
    guarded: true,
    body: {
      ways: [
        { kind: "google", addedAt: "2026-01-02T03:04:05Z", current: true },
      ],
    },
  },
  { path: "/auth/providers", guarded: false, body: ["google"] },
  {
    path: "/invitations/secret-token",
    guarded: false,
    body: acmeInvitation,
  },
  { path: "/orgs", guarded: true, body: { organizations: [acme] } },
  { path: "/orgs/acme", guarded: true, body: acme },
  {
    path: "/orgs/acme/deletion-preview",
    guarded: true,
    body: acmeDeletionPreview,
  },
  { path: "/orgs/acme/email-domains", guarded: true, body: { domains: [] } },
  { path: "/orgs/acme/unowned-email", guarded: true, body: { bots: [] } },
  { path: "/orgs/acme/exports", guarded: true, body: { exports: [] } },
  {
    path: "/orgs/acme/groups",
    guarded: true,
    body: { groups: [engineering] },
  },
  { path: "/orgs/acme/groups/eng", guarded: true, body: engineering },
  {
    path: "/orgs/acme/groups/eng/members",
    guarded: true,
    body: engineeringMembers,
  },
  {
    path: "/orgs/acme/projects",
    guarded: true,
    body: { projects: [frontend] },
  },
  { path: "/orgs/acme/projects/frontend", guarded: true, body: frontend },
  {
    path: "/orgs/acme/projects/frontend/members",
    guarded: true,
    body: [{ memberGrn: alice.grn }],
  },
  { path: "/orgs/acme/members", guarded: true, body: [aliceMembership] },
  {
    path: `/orgs/acme/members/${encodeURIComponent(alice.grn)}/access`,
    guarded: true,
    body: aliceAccess,
  },
  {
    path: "/orgs/acme/invitations",
    guarded: true,
    body: { invitations: [], mails: false },
  },
  { path: "/orgs/acme/operators", guarded: true, body: [fieldOne] },
  { path: "/orgs/acme/operators/field-one", guarded: true, body: fieldOne },
  {
    path: "/orgs/acme/operators/field-one/keys",
    guarded: true,
    body: { keys: [fieldOneKey] },
  },
  {
    path: "/orgs/acme/apps",
    guarded: true,
    body: [botConnector, deployHelper],
  },
  {
    path: "/orgs/acme/apps/garam-bot-connector",
    guarded: true,
    body: botConnector,
  },
  {
    path: "/orgs/acme/installations",
    guarded: true,
    body: [botConnectorInstallation],
  },
  {
    path: "/orgs/acme/installations/garam-bot-connector",
    guarded: true,
    body: botConnectorInstallation,
  },
  {
    path: "/orgs/acme/installations/garam-bot-connector/instances",
    guarded: true,
    body: [fieldBot],
  },
  {
    path: "/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c",
    guarded: true,
    body: fieldBot,
  },
  {
    path: "/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c/keys",
    guarded: true,
    body: { keys: [fieldBotKey] },
  },
  {
    path: "/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c/report",
    guarded: true,
    body: { lastContactAt: "2026-11-10T08:00:00Z", report: null },
  },
  {
    path: "/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c/declarations",
    guarded: true,
    body: { declarations: [] },
  },
  {
    path: "/orgs/acme/bots",
    guarded: true,
    body: { bots: [reportedAgent] },
  },
  { path: "/me/chats", guarded: true, body: { conversations: [], unread: 0 } },
  { path: "/orgs/acme/presence", guarded: true, body: { entries: [] } },
  { path: "/orgs/acme/contacts/lookup", guarded: true, body: { entries: [] } },
  { path: "/orgs/acme/registered-bots", guarded: true, body: { bots: [] } },
  { path: "/orgs/acme/chat/bots", guarded: true, body: { bots: [] } },
  { path: "/orgs/acme/model-routes", guarded: true, body: { routes: [] } },
  { path: "/orgs/acme/work/waiting", guarded: true, body: { tasks: [] } },
  { path: "/orgs/acme/work/bots", guarded: true, body: { bots: [] } },
  {
    path: "/orgs/acme/bots/:bot/finished-tasks",
    guarded: true,
    body: { tasks: [] },
  },
  {
    path: "/orgs/acme/bots/1c3d5e7f90a2b4c6/events",
    guarded: true,
    body: {
      events: [
        {
          at: "2026-01-03T04:05:06Z",
          kind: "runtime",
          state: "disconnected",
          previous: "connected",
        },
        {
          at: "2026-01-02T03:10:00Z",
          kind: "provisioning",
          state: "failed",
          previous: "provisioned",
        },
      ],
    },
  },
  { path: "/orgs/acme/iam-policies", guarded: true, body: acmePolicies },
  {
    path: "/registry",
    guarded: true,
    body: {
      services: [
        {
          name: "iam",
          types: [],
          actions: ["iam:bot.tool-call", "iam:document.read"].map((name) => ({
            name,
            principals: ["Iam::User"],
            resources: ["Iam::Org"],
          })),
        },
      ],
    },
  },
  { path: "/orgs/acme/audit-records", guarded: true, body: acmeAuditPage },
  {
    path: "/orgs/acme/access-log",
    guarded: true,
    body: {
      lines: [],
      automaticCount: 0,
      deniedSince: "2026-01-01T00:00:00Z",
      openedWithheld: false,
    },
  },
  ...[denyDeletes, engineeringAdmins].map((detail) => ({
    path: `/orgs/acme/iam-policies/${detail.policy.id}`,
    guarded: true,
    body: detail,
  })),
];

const PermissionCheckRequest = z.object({
  checks: z.array(
    z.object({
      action: z.string(),
      resource: z.object({ type: z.string(), id: z.string() }).optional(),
    }),
  ),
});

/**
 * The action the platform answers only on the organization and refuses
 * on a policy (permission_check.go), with the whole request. Every
 * other policy write it answers on either.
 */
const ON_THE_ORGANIZATION_ONLY = ["iam:permit.write"];

/**
 * Answers Acme's permission checks with `decide(action)` for each pair,
 * in the order asked, as the server does, and refuses a request that
 * pairs `iam:permit.write` with a resource, 400.
 */
export function answerPermissionChecks(
  decide: (action: string) => "allow" | "deny" | "unknown",
) {
  return http.post(
    `${API_URL}/v1/orgs/acme/permission-checks`,
    async ({ request }) => {
      const { checks } = PermissionCheckRequest.parse(await request.json());
      const misplaced = checks.find(
        (check) =>
          ON_THE_ORGANIZATION_ONLY.includes(check.action) &&
          check.resource !== undefined,
      );
      if (misplaced) {
        return problem(
          400,
          "invalid_argument",
          `${misplaced.action} is not checked on a ${misplaced.resource?.type}`,
        );
      }
      return HttpResponse.json({
        results: checks.map((check) => ({
          ...check,
          decision: decide(check.action),
        })),
      });
    },
  );
}

/**
 * Answers Acme's permission explanations with `explain(action)`, as
 * garam does for the one pair the query names.
 */
export function answerExplanations(
  explain: (
    action: string,
  ) => Omit<PermissionExplanation, "action" | "resource">,
) {
  return http.get(
    `${API_URL}/v1/orgs/acme/permission-explanation`,
    ({ request }) => {
      const action = new URL(request.url).searchParams.get("action") ?? "";
      return HttpResponse.json({ action, ...explain(action) });
    },
  );
}

/** Alice's owner role allows an action, as garam explains it. */
export const ownerAllows: Omit<PermissionExplanation, "action" | "resource"> = {
  decision: "allow",
  basis: "policy-service",
  grounds: [
    {
      kind: "role-link",
      policy: "link-owner-0123456789abcdef0123456789abcdef",
      role: "owner",
      path: "organization",
    },
  ],
};

/** The signed-in happy path: Alice owns Acme, which holds one of each. */
/**
 * What `searchOrg` answers over the fixtures above: acme's objects of
 * each kind whose name or identifier holds `q`, case aside, at most
 * `limit` of each with the count of the rest. Another organization
 * holds none.
 */
function searchFixtures(org: string, q: string, limit: number): OrgSearch {
  const kinds: [FoundKind, { grn: string; name?: string }[]][] = [
    [
      "person",
      [{ grn: aliceMembership.userGrn, name: aliceMembership.nickname }],
    ],
    ["bot", [{ grn: reportedAgent.grn }]],
    ["team", [engineering]],
    ["policy", [earlierEnginePolicy]],
    ["project", [frontend]],
  ];
  const needle = q.trim().toLowerCase();
  const holds = (text: string | undefined) =>
    text !== undefined && text.toLowerCase().includes(needle);
  return {
    found: kinds.map(([kind, objects]) => {
      const matched =
        org === "acme"
          ? objects
              .filter(
                ({ grn, name }) =>
                  holds(name) || holds(parseGrn(grn)?.identifier),
              )
              .map(({ grn, name }) => ({ grn, name }))
          : [];
      return {
        kind,
        objects: matched.slice(0, limit),
        more: Math.max(0, matched.length - limit),
      };
    }),
  };
}

/** The identifier the mock issues to the policy a test creates. */
export const CREATED_POLICY_ID = "p-c0ffee00c0ffee00c0ffee00c0ffee00";

const PolicyWrite = z.object({
  name: z.string().optional(),
  body: z.object({
    kind: z.enum(["guardrail", "permit", "role-link"]),
    text: z.string().optional(),
    roleLink: z
      .object({
        role: z.string(),
        scope: z.enum(["organization", "team-or-project"]),
        principal: z.string(),
        resource: z.string(),
      })
      .optional(),
  }),
});

function invalid(message: string) {
  return problem(400, "invalid_argument", message);
}

/**
 * What the platform refuses of a body (ADR-0169), 400 with the reason:
 * Cedar the service cannot parse, a role link its membership derives, a
 * link whose principal is its resource, and a body missing its half.
 */
function refusedBody(body: z.infer<typeof PolicyWrite>["body"]) {
  if (body.kind === "role-link") {
    const link = body.roleLink;
    if (link === undefined) return "a role link carries its roleLink";
    if (
      link.scope === "organization" &&
      parseGrn(link.principal)?.serviceType === "user"
    ) {
      return "a user's organization role is its membership's and is not written here";
    }
    if (link.scope === "team-or-project" && link.principal === link.resource) {
      return "a team's or project's own scoped link is derived from it and is not written here";
    }
    return null;
  }
  if (body.text === undefined || body.text.trim() === "") {
    return "a guardrail or a permit carries its Cedar text";
  }
  if (!body.text.includes("(")) {
    return "unexpected token at line 1: expected a policy";
  }
  return null;
}

/** The id of the Cowork page the default search finds. */
export const COWORK_PLAN_ID = "c0ffee00-0000-4000-8000-00000000plan";

export const handlers = [
  // No page is followed unless a test says so: the port reads it instead.
  http.get("*/cowork/nodes/:node/live/stream", () => HttpResponse.error()),
  // The console's own reads of Cowork, answered by its route. It is
  // loaded when first asked, since it reads the client under test.
  http.get("*/reads/cowork/:name", async ({ request, params }) => {
    const { GET } = await import("@/app/reads/cowork/[name]/route");
    return GET(request, {
      params: Promise.resolve({ name: String(params.name) }),
    });
  }),
  http.get("*/reads/statuses", async ({ request }) => {
    const { GET } = await import("@/app/reads/statuses/route");
    return GET(request);
  }),
  http.get(`${API_URL}/v1/orgs/:org/seats`, () =>
    HttpResponse.json({ seats: [] }),
  ),
  http.get(`${API_URL}/v1/me/preferences`, () => HttpResponse.json({})),
  http.get(`${API_URL}/v1/me/bot-seats`, () =>
    HttpResponse.json({ seats: [] }),
  ),
  // A server without skills, until a test says one has them.
  http.get(`${API_URL}/v1/orgs/:org/skills`, () =>
    problem(404, "not_found", "no such route"),
  ),
  // No bot has asked anything, until a test says one has.
  http.get(`${API_URL}/v1/orgs/:org/chat/cards`, () =>
    HttpResponse.json({ cards: [] }),
  ),
  http.get(`${API_URL}/v1/me/chat-cards`, () =>
    HttpResponse.json({ cards: [] }),
  ),
  // A server that holds no tasks, until a test says one does.
  http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
    problem(404, "not_found", "no such route"),
  ),
  // A server that offers garam's staff no access, until a test says one
  // does.
  http.get(`${API_URL}/v1/orgs/:org/staff-grants`, () =>
    problem(404, "not_found", "there is no such access"),
  ),
  ...routes.map(({ path, body }) =>
    http.get(`${API_URL}/v1${path}`, () => HttpResponse.json(body)),
  ),
  http.get(`${API_URL}/v1/orgs/:org/search`, ({ params, request }) => {
    const query = new URL(request.url).searchParams;
    return HttpResponse.json(
      searchFixtures(
        String(params.org),
        query.get("q") ?? "",
        Number(query.get("limit") ?? 5),
      ),
    );
  }),
  // Cowork's search, by title or body: one page, "Launch plan", whose
  // body speaks of the rollout.
  http.get(`${API_URL}/v1/orgs/:org/cowork/page-search`, ({ request }) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    return HttpResponse.json({
      pages:
        "launch plan rollout".includes(q) && q !== ""
          ? [coworkPage({ id: COWORK_PLAN_ID, title: "Launch plan" })]
          : [],
    });
  }),
  // A check stores nothing: it says what a save would refuse, and reads
  // no choices out of any text, as of a policy only code can edit.
  http.post(
    `${API_URL}/v1/orgs/acme/iam-policies/check`,
    async ({ request }) => {
      const { kind, text } = (await request.json()) as {
        kind: "guardrail" | "permit";
        text?: string;
      };
      const refusal = refusedBody({ kind, text: text ?? "" });
      return HttpResponse.json(
        refusal === null
          ? { problems: [] }
          : { problems: [{ message: refusal, line: 1, column: 1 }] },
      );
    },
  ),
  http.post(`${API_URL}/v1/orgs/acme/iam-policies`, async ({ request }) => {
    const { name, body } = PolicyWrite.parse(await request.json());
    const refusal = refusedBody(body);
    if (name === undefined || name.trim() === "")
      return invalid("a policy is named");
    if (refusal !== null) return invalid(refusal);
    return HttpResponse.json(
      {
        id: CREATED_POLICY_ID,
        name,
        kind: body.kind,
        status: "draft",
        defaultVersion: 1,
      } satisfies IamPolicy,
      { status: 201 },
    );
  }),
  http.post(
    `${API_URL}/v1/orgs/acme/iam-policies/:policy/versions`,
    async ({ params, request }) => {
      const detail = [denyDeletes, engineeringAdmins].find(
        ({ policy }) => policy.id === params.policy,
      );
      if (detail === undefined) {
        return problem(404, "not_found", "no such policy");
      }
      const { body } = PolicyWrite.parse(await request.json());
      if (body.kind !== detail.policy.kind) {
        return invalid(
          `a ${detail.policy.kind} takes a ${detail.policy.kind} body`,
        );
      }
      const refusal = refusedBody(body);
      if (refusal !== null) return invalid(refusal);
      return HttpResponse.json(
        { version: detail.versions.length + 1 },
        { status: 201 },
      );
    },
  ),
  // An owner may take every action, by the owner role.
  answerPermissionChecks(() => "allow"),
  answerExplanations(() => ownerAllows),
  // A garam with no mail service.
  http.get(`${API_URL}/v1/orgs/acme/bots/:bot/email`, () =>
    problem(409, "failed_precondition", "no mail service", {
      reason: "email_unconfigured",
    }),
  ),
  http.get(`${API_URL}/v1/orgs/acme/permission-holders`, () =>
    HttpResponse.json({
      holders: [{ type: "user", grn: alice.grn, nickname: alice.nickname }],
    }),
  ),
];

/** What the backend answers on a route it guards, without a session. */
function noSession() {
  return problem(401, "unauthenticated", "no session");
}

/**
 * Signed out: every route the backend guards refuses, and the public
 * ones keep answering. A route the fixtures do not model is left
 * unhandled, so a page reading one fails by name rather than on a 401
 * nothing decided.
 */
export function signedOut() {
  return [
    ...routes
      .filter((route) => route.guarded)
      .map(({ path }) => http.get(`${API_URL}/v1${path}`, noSession)),
    http.post(`${API_URL}/v1/orgs/acme/permission-checks`, noSession),
  ];
}

/**
 * Signed out, with the backend advertising the given providers.
 * `/auth/providers` is public, so what it answers is the login page's
 * input whether or not the caller holds a session.
 */
export function signedOutWith(providers: string[]) {
  return [
    ...signedOut(),
    http.get(`${API_URL}/v1/auth/providers`, () =>
      HttpResponse.json(providers),
    ),
  ];
}
