import { redirect } from "next/navigation";

import { getSession } from "@/features/auth";
import {
  CONNECTOR,
  getOrg,
  listConnectionProviders,
  listConnections,
  listModelRoutes,
  lookupBotPlaces,
  lookupOrgMembers,
  lookupPlaceReport,
  readPendingInvitations,
} from "@/features/orgs";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { readMemberChoices } from "../../../../_components/member-choices";
import { orgHref } from "../../../../_components/navigation";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { AddMember } from "./_components/add-member";
import type { BotSetup } from "./_components/bot-form";
import type { PersonSetup } from "./_components/person-form";

/** Head metadata for the add-member route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ kind?: string }>;
};

/**
 * Adds a member of either kind. Each kind asks its own permission, and
 * one refused is not offered. A bot is made here where a cluster of the
 * organization hosts bots (garam-bot ADR 0097 decision 4); where none
 * does, the Bot side is the create page's own (`agents/new`).
 */
export default async function AddMemberPage({ params, searchParams }: Params) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const t = translator(await readLocale());
  const kind = query.kind === "bot" ? "bot" : "person";
  const [organization, places, permissions] = await Promise.all([
    getOrg(org),
    lookupBotPlaces(org),
    checkPermissions(org, {
      invite: { action: "iam:org.invitation-manage" },
      create: { action: "iam:bot.create" },
      connectors: { action: "iam:connection.manage" },
      manage: {
        action: "iam:instance.register",
        resource: { type: "installation", id: CONNECTOR },
      },
    }),
  ]);
  const header = <PageHeader title={t("addMember.title")} />;
  if (organization.status !== "ok") {
    return (
      <>
        {header}
        <ApiUnreachable subject={t("agentPage.new.subject")} />
      </>
    );
  }

  const mayInvite = permissions.get("invite") !== "denied";
  const mayCreate = permissions.get("create") !== "denied";
  const hosts = places.status === "ok" && places.data.length > 0;
  if (kind === "bot" && mayCreate && !hosts) {
    redirect(orgHref(org, "agents/new"));
  }
  if (!mayInvite && !(mayCreate && hosts)) {
    return (
      <>
        {header}
        <RefusedRead subject={t("admin.members.subject.members")} />
      </>
    );
  }

  return (
    <div data-add-page="" className="flex flex-col gap-4">
      <AddMember
        org={org}
        kind={kind}
        person={mayInvite ? await readPerson(org) : undefined}
        bot={
          mayCreate && places.status === "ok" && places.data.length > 0
            ? await readBot(org, places.data, {
                connectors: permissions.get("connectors") !== "denied",
                manage: permissions.get("manage") !== "denied",
              })
            : undefined
        }
      />
    </div>
  );
}

async function readPerson(org: string): Promise<PersonSetup> {
  const [pending, people, session] = await Promise.all([
    readPendingInvitations(org),
    lookupOrgMembers(org),
    getSession(),
  ]);
  const self = session.status === "signed-in" ? session.user.grn : null;
  return {
    mails: pending.status === "ok" && pending.data.mails,
    // What is above a member is a role's to give, never a permit's
    // (ADR-0436), so it is read off the caller's own role.
    admins:
      people.status === "ok" &&
      people.data.some(
        (person) => person.userGrn === self && person.role !== "member",
      ),
  };
}

async function readBot(
  org: string,
  places: BotSetup["places"],
  may: { connectors: boolean; manage: boolean },
): Promise<BotSetup> {
  const [routes, reports, choices, connections, providers] = await Promise.all([
    listModelRoutes(org),
    Promise.all(
      places.map(async (place) => ({
        key: `${place.installation}/${place.instance}`,
        read: await lookupPlaceReport(org, place.installation, place.instance),
      })),
    ),
    readMemberChoices(org, undefined, {}),
    may.connectors ? listConnections(org) : null,
    may.connectors ? listConnectionProviders(org) : null,
  ]);
  const answered = reports.flatMap(({ key, read }) =>
    read.status === "ok" ? [{ key, ...read.data }] : [],
  );
  return {
    places,
    canManage: may.manage,
    routes: routes.status === "ok" ? routes.data : null,
    defaultEngine: routes.defaultEngine,
    namespaces: Object.fromEntries(answered.map((r) => [r.key, r.namespaces])),
    // A report that was not read says nothing of a connection.
    unconnected: answered
      .filter((r) => r.lastContactAt === null)
      .map((r) => r.key),
    teams: choices.teamChoices,
    connectors:
      connections?.status === "ok" && providers?.status === "ok"
        ? {
            held: connections.data.map((one) => ({
              name: one.name,
              provider: one.provider,
              allBots: one.allowList.allBots,
            })),
            offered: providers.data.map((one) => one.id),
          }
        : null,
  };
}
