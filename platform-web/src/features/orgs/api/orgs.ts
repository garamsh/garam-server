import { notFound } from "next/navigation";
import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  garamFetchEveryPage,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { parseGrn } from "@/lib/grn";

/** An organization, as the API returns one. */
export type Organization = components["schemas"]["Organization"];
/** A group inside an organization, as the API returns one. */
export type Group = components["schemas"]["Group"];
/**
 * One member of a group, as the API returns one: a GRN and nothing
 * else. It may name a user or an agent, and nothing guarantees it
 * still names either — resolving it is the reader's job.
 */
export type GroupMember = components["schemas"]["MemberRef"];
/** A project inside an organization, as the API returns one. */
export type Project = components["schemas"]["Project"];
/** One person's membership of an organization, as the API returns one. */
export type Member = components["schemas"]["Member"];
/** A pending invitation and its bearer token, as the API returns one. */
export type Invitation = components["schemas"]["Invitation"];
/** An invitation that can still be accepted, without its token. */
export type PendingInvitation = components["schemas"]["PendingInvitation"];

/** The pending invitations, and whether this garam mails one. */
export type PendingInvitationList = {
  invitations: PendingInvitation[];
  mails: boolean;
};
/**
 * An agent an operator provisioned outside garam, as the API returns
 * one. What the operator reports about its pod and what the agent
 * reports about itself are separate facts, and neither substitutes for
 * the other (ADR-0053).
 */
export type Agent = components["schemas"]["Bot"];
/**
 * An operator an organization has registered, as the API returns one,
 * and where it stands in obtaining a certificate. The record says garam
 * holds one; neither it nor the state says whether the operator is
 * running or reachable (ADR-0045) — `enrolled` is an operator that
 * obtained a certificate and not one that is alive. Its name is what
 * the organization calls it and is not unique; the GRN is its identity
 * (ADR-0074).
 */
export type Operator = components["schemas"]["Operator"];
/**
 * What deleting an organization would destroy, counted by garam at the
 * moment of the read and unfiltered by what the caller may list
 * (ADR-0065).
 */
export type OrgDeletionPreview = components["schemas"]["OrgDeletionPreview"];

/**
 * What a read returned, or the fact that the API never answered. An
 * empty answer and an unanswered read are different states, and a page
 * that cannot tell them apart reports "none" for an outage.
 */
export type OrgRead<T> = { status: "ok"; data: T } | { status: "unreachable" };

/**
 * What a read inside an organization returned where a refusal is a
 * state of its own rather than not-found: a group, its members, or a
 * list a page only looks names up in. It is for a page that also reads
 * the organization itself, whose refusal stays not-found (ADR-0011),
 * so a refusal here tells nothing about an organization that is not
 * the caller's.
 */
export type RefusableRead<T> = OrgRead<T> | { status: "forbidden" };

// What the seam parses each of this feature's reads against. Every
// parser is tied to the type `platform/api/openapi.yaml` generated, in
// both directions: a field the specification adds, drops or retypes
// fails the typecheck here rather than reaching a page as a cast, and a
// field only the parser demands fails it rather than refusing a valid
// response as a contract violation.

/**
 * A GRN the console can read. Refusing a malformed one at the seam is
 * what makes `slugFromGrn` total everywhere downstream — the field is
 * otherwise a throw at whichever render or Server Action reaches it
 * first.
 */
export const GrnParser = z.string().refine((value) => parseGrn(value) !== null);

const RoleParser = parserFor<components["schemas"]["Role"]>()(
  z.enum(["owner", "admin", "member"]),
);

export const OrganizationParser = parserFor<Organization>()(
  z.object({
    grn: GrnParser,
    name: z.string(),
    // `listOrgs` answers the caller's own.
    role: RoleParser.optional(),
    errands: z.boolean().optional(),
    botInternet: z.enum(["open", "listed"]).optional(),
    botHosts: z.array(z.string()).optional(),
    createdAt: z.string(),
  }),
);

/** A role a team is given on its organization or a project of it. */
export type GroupGrant = components["schemas"]["GroupGrant"];

const GroupGrantParser = parserFor<GroupGrant>()(
  z.object({
    resourceGrn: GrnParser,
    resourceName: z.string(),
    role: z.enum(["admin", "member"]),
    grantedBy: GrnParser,
    grantedAt: z.string(),
  }),
);

export const GroupParser = parserFor<Group>()(
  z.object({
    grn: GrnParser,
    name: z.string(),
    orgGrn: GrnParser,
    parent: GrnParser.nullable(),
    path: z.array(z.string()),
    about: z.string().optional(),
    contact: z
      .object({
        id: z.string(),
        name: z.string().optional(),
        receives: z.boolean(),
      })
      .optional(),
    roles: z.array(RoleParser),
    grants: z.array(GroupGrantParser),
  }),
);

export const GroupMemberParser = parserFor<GroupMember>()(
  z.object({ memberGrn: GrnParser }),
);

export const ProjectParser = parserFor<Project>()(
  z.object({
    grn: GrnParser,
    name: z.string(),
    orgGrn: GrnParser,
    roles: z.array(RoleParser),
  }),
);

const MemberParser = parserFor<Member>()(
  z.object({
    userGrn: GrnParser,
    nickname: z.string().optional(),
    role: RoleParser,
    since: z.string(),
    suspendedAt: z.string().optional(),
    invitedBy: GrnParser.optional(),
  }),
);

export const InvitationParser = parserFor<Invitation>()(
  z.object({
    token: z.string().optional(),
    orgGrn: GrnParser,
    role: RoleParser,
    expiresAt: z.string(),
  }),
);

const PendingInvitationParser = parserFor<PendingInvitation>()(
  z.object({
    id: z.string(),
    role: RoleParser,
    createdByGrn: GrnParser,
    createdAt: z.string(),
    expiresAt: z.string(),
    emailed: z.boolean(),
  }),
);

export const AgentParser = parserFor<Agent>()(
  z.object({
    grn: GrnParser,
    name: z.string().optional(),
    orgGrn: GrnParser,
    provisioningState: z.enum(["pending", "provisioned", "ready", "failed"]),
    runtimeState: z.enum(["unknown", "connected", "disconnected"]),
    assignment: z
      .object({
        assigneeGrn: GrnParser,
        epoch: z.number(),
        since: z.string(),
      })
      .optional(),
    generation: z.string().optional(),
    createdAt: z.string(),
    updatedAt: z.string(),
    provisioningSince: z.string(),
    runtimeSince: z.string(),
    contactPublic: z.boolean(),
  }),
);

export const OperatorParser = parserFor<Operator>()(
  z.object({
    grn: GrnParser,
    name: z.string(),
    description: z.string(),
    orgGrn: GrnParser,
    registeredBy: GrnParser,
    createdAt: z.string(),
    controlEndpoint: z.string().optional(),
    manager: GrnParser.optional(),
  }),
);

const CountParser = z.number().int().nonnegative();

const OrgDeletionPreviewParser = parserFor<OrgDeletionPreview>()(
  z.object({
    counts: z.object({
      groups: CountParser,
      projects: CountParser,
      members: CountParser,
      invitations: CountParser,
      policies: CountParser,
      bots: CountParser,
      operators: CountParser,
      documents: CountParser,
      files: CountParser,
    }),
    apps: z.array(
      z.object({
        name: z.string(),
        organizations: CountParser.min(1),
        botsLeft: CountParser,
      }),
    ),
    clusters: z.array(
      z.object({ name: z.string(), bots: CountParser, reachable: z.boolean() }),
    ),
    ordersKept: CountParser,
    confirmation: z.string(),
  }),
);

/** Organizations the signed-in user belongs to. */
export function listOrgs(): Promise<Organization[]> {
  return garamFetchEveryPage(
    "/orgs",
    OrganizationPageParser,
    (page) => page.organizations,
  );
}

/** One organization by slug. */
export function getOrg(org: string): Promise<OrgRead<Organization>> {
  return orgRead(
    garamFetchAuthenticated(`/orgs/${orgPath(org)}`, OrganizationParser),
  );
}

/**
 * What deleting the organization would destroy. It is authorized on
 * the delete itself (ADR-0065), so a caller who may not delete is
 * refused it, and that refusal is returned rather than not-found.
 */
export function getOrgDeletionPreview(
  org: string,
): Promise<RefusableRead<OrgDeletionPreview>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/deletion-preview`,
      OrgDeletionPreviewParser,
    ),
  );
}

/** The people who belong to an organization. */
export function listOrgMembers(org: string): Promise<OrgRead<Member[]>> {
  return orgRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/members`,
      z.array(MemberParser),
    ),
  );
}

/** The groups an organization holds. */
export function listGroups(org: string): Promise<OrgRead<Group[]>> {
  return orgRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/groups`,
      GroupPageParser,
      (page) => page.groups,
    ),
  );
}

/** One group of an organization, by its identifier. */
export function getGroup(
  org: string,
  group: string,
): Promise<RefusableRead<Group>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/groups/${orgPath(group)}`,
      GroupParser,
    ),
  );
}

/**
 * The groups of an organization, for a page that only looks names up
 * in them: a refusal is returned rather than answered with not-found.
 */
export function lookupGroups(org: string): Promise<RefusableRead<Group[]>> {
  return refusableRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/groups`,
      GroupPageParser,
      (page) => page.groups,
    ),
  );
}

/**
 * The groups the signed-in caller belongs to, in one request
 * (`member=me`), with a refusal as a state of its own.
 */
export function lookupMyGroups(org: string): Promise<RefusableRead<Group[]>> {
  return refusableRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/groups?member=me`,
      GroupPageParser,
      (page) => page.groups,
    ),
  );
}

/** The members of one group of an organization. */
export function listGroupMembers(
  org: string,
  group: string,
): Promise<RefusableRead<GroupMember[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/groups/${orgPath(group)}/members`,
      z.array(GroupMemberParser),
    ),
  );
}

/**
 * The people of an organization, for a page that only looks names up
 * in them: a refusal is returned rather than answered with not-found.
 */
export function lookupOrgMembers(
  org: string,
): Promise<RefusableRead<Member[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/members`,
      z.array(MemberParser),
    ),
  );
}

/**
 * The invitations of an organization that can still be accepted, and
 * whether this garam mails an invitation (ADR-0359). A caller without
 * `iam:org.invitation-manage` is refused them, and that refusal is returned
 * rather than answered with not-found.
 */
export function readPendingInvitations(
  org: string,
): Promise<RefusableRead<PendingInvitationList>> {
  let mails = false;
  return refusableRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/invitations`,
      PendingInvitationPageParser,
      (page) => {
        mails = page.mails;
        return page.invitations;
      },
    ).then((invitations) => ({ invitations, mails })),
  );
}

/** The pending invitations alone, for a page that does not invite. */
export async function lookupPendingInvitations(
  org: string,
): Promise<RefusableRead<PendingInvitation[]>> {
  const read = await readPendingInvitations(org);
  return read.status === "ok"
    ? { status: "ok", data: read.data.invitations }
    : read;
}

/**
 * The agents of an organization, for a page that only looks names up
 * in them: a refusal is returned rather than answered with not-found.
 */
export function lookupAgents(org: string): Promise<RefusableRead<Agent[]>> {
  return refusableRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/bots`,
      AgentPageParser,
      (page) => page.bots,
    ),
  );
}

/** One change of an agent's state, as the API lists it (#2206). */
export type AgentEvent = components["schemas"]["BotEvent"];

const AgentEventParser = parserFor<AgentEvent>()(
  z.object({
    at: z.string(),
    kind: z.enum(["provisioning", "runtime"]),
    state: z.string(),
    previous: z.string(),
  }),
);

// Every list answers a page at a time, its entries under a field of
// their own and the next page's token beside them (ADR-0329). The reads
// below read each list whole, page after page.
const NextPageTokenParser = z.string().optional();

const OrganizationPageParser = parserFor<
  components["schemas"]["OrganizationPage"]
>()(
  z.object({
    organizations: z.array(OrganizationParser),
    nextPageToken: NextPageTokenParser,
  }),
);

const GroupPageParser = parserFor<components["schemas"]["GroupPage"]>()(
  z.object({
    groups: z.array(GroupParser),
    nextPageToken: NextPageTokenParser,
  }),
);

const ProjectPageParser = parserFor<components["schemas"]["ProjectPage"]>()(
  z.object({
    projects: z.array(ProjectParser),
    nextPageToken: NextPageTokenParser,
  }),
);

const PendingInvitationPageParser = parserFor<
  components["schemas"]["PendingInvitationPage"]
>()(
  z.object({
    invitations: z.array(PendingInvitationParser),
    mails: z.boolean(),
    nextPageToken: NextPageTokenParser,
  }),
);

const AgentPageParser = parserFor<components["schemas"]["BotPage"]>()(
  z.object({
    bots: z.array(AgentParser),
    nextPageToken: NextPageTokenParser,
  }),
);

const AgentEventPageParser = parserFor<components["schemas"]["BotEventPage"]>()(
  z.object({
    events: z.array(AgentEventParser),
    nextPageToken: NextPageTokenParser,
  }),
);

/**
 * An agent's recent changes of state, newest first. A refusal is
 * returned rather than answered with not-found: the card says so.
 */
export function lookupAgentEvents(
  org: string,
  agent: string,
): Promise<RefusableRead<AgentEvent[]>> {
  return refusableRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/bots/${orgPath(agent)}/events`,
      AgentEventPageParser,
      (page) => page.events,
    ),
  );
}

/** The projects an organization owns. */
export function getProject(
  org: string,
  project: string,
): Promise<RefusableRead<Project>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/projects/${orgPath(project)}`,
      ProjectParser,
    ),
  );
}

export function listProjectMembers(
  org: string,
  project: string,
): Promise<RefusableRead<GroupMember[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/projects/${orgPath(project)}/members`,
      z.array(GroupMemberParser),
    ),
  );
}

export function listProjects(org: string): Promise<OrgRead<Project[]>> {
  return orgRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/projects`,
      ProjectPageParser,
      (page) => page.projects,
    ),
  );
}

/**
 * The projects of an organization, for a page that also reads the
 * organization: a refusal is returned rather than answered with
 * not-found.
 */
export function lookupProjects(org: string): Promise<RefusableRead<Project[]>> {
  return refusableRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/projects`,
      ProjectPageParser,
      (page) => page.projects,
    ),
  );
}

/** One role a member holds, with where it comes from (ADR-0363). */
export type AccessEntry = components["schemas"]["AccessEntry"];

const MemberAccessParser = parserFor<components["schemas"]["MemberAccess"]>()(
  z.object({
    memberGrn: GrnParser,
    entries: z.array(
      parserFor<AccessEntry>()(
        z.object({
          resourceGrn: GrnParser,
          resourceName: z.string(),
          role: RoleParser,
          source: z.object({
            kind: z.enum(["membership", "group", "project"]),
            grn: GrnParser,
            name: z.string(),
          }),
          standing: z.enum([
            "held",
            "ownerNotInTeam",
            "ownerNotInProject",
            "suspended",
          ]),
        }),
      ),
    ),
  }),
);

/**
 * Every role a person or a bot holds in the organization and where
 * each comes from: the membership, a team they are in, or a project
 * they are in. A refusal is a state of its own, for a page that reads
 * the member some other way.
 */
export async function lookupMemberAccess(
  org: string,
  member: string,
): Promise<RefusableRead<AccessEntry[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/members/${encodeURIComponent(member)}/access`,
      MemberAccessParser,
    ),
  );
  return read.status === "ok"
    ? { status: "ok", data: read.data.entries }
    : read;
}

/** The operators an organization has registered. */
export function listOperators(org: string): Promise<OrgRead<Operator[]>> {
  return orgRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/operators`,
      z.array(OperatorParser),
    ),
  );
}

/** One operator of an organization, by its identifier. */
export function getOperator(
  org: string,
  operator: string,
): Promise<RefusableRead<Operator>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/operators/${orgPath(operator)}`,
      OperatorParser,
    ),
  );
}

/**
 * The operators of an organization, for a page that only chooses from
 * them: a refusal is returned rather than answered with not-found.
 */
export function lookupOperators(
  org: string,
): Promise<RefusableRead<Operator[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/operators`,
      z.array(OperatorParser),
    ),
  );
}

/** The agents an organization holds. */
export function listAgents(org: string): Promise<OrgRead<Agent[]>> {
  return orgRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/bots`,
      AgentPageParser,
      (page) => page.bots,
    ),
  );
}

/**
 * The answers an org-scoped read has, applied by the read itself so
 * that no section can hold a different set. An unanswered read is a
 * state the page renders. A denied read and a missing organization are
 * one answer to a visitor — the organization is not theirs to see — and
 * 404 is what every section gives for it (ADR-0011). Every other
 * rejection travels on: a rejected session is already a redirect to the
 * login page.
 */
async function orgRead<T>(read: Promise<T>): Promise<OrgRead<T>> {
  try {
    return { status: "ok", data: await read };
  } catch (error) {
    if (error instanceof GaramUnreachableError) {
      return { status: "unreachable" };
    }
    if (
      error instanceof GaramApiError &&
      (error.status === 403 || error.status === 404)
    ) {
      notFound();
    }
    throw error;
  }
}

/**
 * `orgRead` where a refusal is returned rather than folded into
 * not-found (`RefusableRead`). A missing resource is still
 * `notFound()`.
 */
export async function refusableRead<T>(
  read: Promise<T>,
): Promise<RefusableRead<T>> {
  try {
    return { status: "ok", data: await read };
  } catch (error) {
    if (error instanceof GaramApiError && error.status === 403) {
      return { status: "forbidden" };
    }
    // A source that answered with a server error, or never answered, is
    // one read that is missing, not a page that cannot be drawn.
    if (error instanceof GaramApiError && error.status >= 500) {
      return { status: "unreachable" };
    }
    return orgRead(Promise.reject(error));
  }
}

/**
 * Org and group identifiers arrive from the URL, so they are escaped
 * before reuse.
 */
export function orgPath(org: string): string {
  return encodeURIComponent(org);
}
