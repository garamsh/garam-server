import { notFound } from "next/navigation";

import { getSession } from "@/features/auth";
import {
  getOrg,
  listAccessLog,
  lookupGroups,
  lookupProjects,
  lookupStaffGrants,
  slugFromGrn,
  type AccessLogLine,
} from "@/features/orgs";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import {
  AFTER_QUERY,
  staffAccessHref,
  UNTIL_QUERY,
} from "@/lib/staff-access-address";
import { staffReadItem } from "@/lib/staff-read-item";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { SettingsPage } from "../../../../_components/settings/frame";
import { SettingsScreen } from "../../../../_components/settings/screen";
import { OPENS, type Thing } from "./_components/draft";
import { StaffAccess, type ReadRow } from "./_components/staff-access";

/** Head metadata for the route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Props = {
  params: Promise<{ org: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/** How many things read a page of the list shows. */
const READS = 20;

/**
 * What garam's staff may read, as an owner allows it, and what they read
 * (garam ADR-0484). Nobody else has the page, and neither has a garam
 * that offers staff no access. Older readings are `?after=`, a page's
 * token, of the list as it stood at `?until=`.
 */
export default async function StaffAccessPage({ params, searchParams }: Props) {
  const { org } = await params;
  const query = await searchParams;
  const one = (name: string) => {
    const value = query[name];
    return typeof value === "string" ? value : undefined;
  };
  const [organization, grants, session, locale, timeZone] = await Promise.all([
    getOrg(org),
    lookupStaffGrants(org),
    getSession(),
    readLocale(),
    readTimeZone(),
  ]);
  if (grants.status === "forbidden" || grants.status === "unoffered") {
    notFound();
  }
  const t = translator(locale);
  if (grants.status === "unreachable" || session.status !== "signed-in") {
    return (
      <SettingsScreen>
        <SettingsPage title={t("settings.staff.title")}>
          <ApiUnreachable subject={t("settings.staff.title")} />
        </SettingsPage>
      </SettingsScreen>
    );
  }

  // Without a beginning garam reads the last week, and with an end alone
  // all it keeps.
  const until = one(UNTIL_QUERY) ?? new Date().toISOString();
  const [groups, projects, log] = await Promise.all([
    lookupGroups(org),
    lookupProjects(org),
    listAccessLog(org, {
      kind: ["staff"],
      to: until,
      pageSize: READS,
      pageToken: one(AFTER_QUERY),
    }),
  ]);
  const named =
    (kind: Thing["kind"]) => (of: { grn: string; name: string }) => ({
      kind,
      id: slugFromGrn(of.grn),
      name: of.name,
      opens: OPENS,
    });
  const format = new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone,
  });
  const name = organization.status === "ok" ? organization.data.name : org;
  const row = (line: AccessLogLine): ReadRow => ({
    id: line.id,
    what: staffReadItem(t, line.item, name),
    listed: line.count,
    who: line.who.name ?? t("accessLog.staff"),
    when: format.format(new Date(line.at)),
  });
  const next = log.status === "ok" ? log.data.nextPageToken : undefined;
  return (
    <SettingsScreen>
      <StaffAccess
        org={org}
        me={session.user.grn}
        // A state this console does not know may open something.
        grants={grants.data
          .filter((grant) => grant.state !== "ended")
          .map((grant) => ({
            grant,
            until: format.format(new Date(grant.endsAt)),
          }))}
        things={
          groups.status === "ok" && projects.status === "ok"
            ? [
                ...groups.data.map(named("group")),
                ...projects.data.map(named("project")),
              ]
            : null
        }
        reads={log.status === "ok" ? log.data.lines.map(row) : []}
        older={
          next &&
          `${staffAccessHref(org)}?${new URLSearchParams({ [AFTER_QUERY]: next, [UNTIL_QUERY]: until })}`
        }
        failure={
          log.status === "ok"
            ? undefined
            : t(
                log.status === "forbidden"
                  ? "audit.sideRefused"
                  : "shared.apiUnreachableBody",
                { subject: t("settings.staff.readSubject") },
              )
        }
      />
    </SettingsScreen>
  );
}
