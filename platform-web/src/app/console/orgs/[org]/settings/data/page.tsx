import { notFound } from "next/navigation";

import { getSession } from "@/features/auth";
import { getOrg, lookupOrgExports, type OrgExport } from "@/features/orgs";
import { companyDataHref } from "@/lib/company-data-address";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { sizeText } from "@/lib/file-size";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { SettingsPage } from "../../../../_components/settings/frame";
import { SettingsScreen } from "../../../../_components/settings/screen";
import { CompanyData, type ExportRow } from "./_components/company-data";

/** Head metadata for the route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Props = {
  params: Promise<{ org: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

/**
 * The organization's data as one file, prepared and downloaded by an
 * owner (garam ADR-0484). Nobody else has the page, and neither has a
 * garam that keeps no files. An older page of the list is `?after=`.
 */
export default async function CompanyDataPage({ params, searchParams }: Props) {
  const { org } = await params;
  const { after } = await searchParams;
  const [, read, session, locale, timeZone] = await Promise.all([
    getOrg(org),
    lookupOrgExports(org, typeof after === "string" ? after : undefined),
    getSession(),
    readLocale(),
    readTimeZone(),
  ]);
  if (read.status === "forbidden" || read.status === "unconfigured") {
    notFound();
  }
  const t = translator(locale);
  if (read.status === "unreachable") {
    return (
      <SettingsScreen>
        <SettingsPage title={t("settings.data.title")}>
          <ApiUnreachable subject={t("settings.data.title")} />
        </SettingsPage>
      </SettingsScreen>
    );
  }

  const me = session.status === "signed-in" ? session.user.grn : null;
  const format = new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone,
  });
  const when = (at: string | undefined) =>
    at === undefined ? undefined : format.format(new Date(at));
  const row = (one: OrgExport): ExportRow => ({
    id: one.id,
    state: one.state,
    asked: format.format(new Date(one.requestedAt)),
    by: one.requestedBy.name,
    mine: one.requestedBy.grn === me,
    started: one.startedAt !== undefined,
    size: one.size === undefined ? undefined : sizeText(t, one.size),
    missed: one.passedCount ?? 0,
    until: when(one.expiresAt),
    deleted: when(one.deletedAt),
  });
  const next = read.data.nextPageToken;
  return (
    <SettingsScreen>
      <CompanyData
        org={org}
        rows={read.data.exports.map(row)}
        next={
          next &&
          `${companyDataHref(org)}?${new URLSearchParams({ after: next })}`
        }
      />
    </SettingsScreen>
  );
}
