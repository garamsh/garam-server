import { CONSOLE_METADATA } from "@/lib/console-metadata";
import {
  getOrg,
  listAccessLog,
  lookupAgents,
  lookupOrgMembers,
  lookupRegisteredBots,
} from "@/features/orgs";

import { SettingsScreen } from "../../../_components/settings/screen";
import { AccessLog } from "./_components/access-log";
import { choicesOf } from "./_components/choices";
import { queryOf, readFilters, type Filters } from "./_components/filters";
import { noticesOf } from "./_components/notices";
import { readWording, rowsOf, timesOf } from "./_components/rows";

/** Head metadata for the audit route, in the request's language. */
export const metadata = CONSOLE_METADATA;

type Params = {
  params: Promise<{ org: string }>;
  searchParams?: Promise<Record<string, string | string[] | undefined>>;
};

const DAY_MS = 86_400_000;
/** How long a refusal is kept (ADR-0148). */
const KEPT_DAYS = 90;

const asked = (filters: Filters, timeZone: string) => {
  const now = Date.now();
  return { now, query: queryOf(filters, timeZone, now) };
};

/**
 * The organization's access log (ADR-0473). The list is garam's to
 * answer, and a refusal is said and never shown as an empty list. The
 * organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011).
 */
export default async function AuditPage({ params, searchParams }: Params) {
  const [{ org }, search, wording] = await Promise.all([
    params,
    searchParams ?? {},
    readWording(),
  ]);
  const { t } = wording;
  const filters = readFilters(search);
  const { now, query } = asked(filters, wording.timeZone);
  const [organization, page, members, registered, agents] = await Promise.all([
    getOrg(org),
    listAccessLog(org, query),
    lookupOrgMembers(org),
    lookupRegisteredBots(org),
    lookupAgents(org),
  ]);
  const name = organization.status === "ok" ? organization.data.name : org;

  let failure: string | undefined;
  let gone: string | undefined;
  if (page.status === "ok") {
    const since = Date.parse(page.data.deniedSince);
    const from = query.from
      ? Date.parse(query.from)
      : query.to
        ? 0
        : now - 7 * DAY_MS;
    // Only where the period reaches past what keeping removed: a young
    // organization has nothing older to have lost.
    if (
      filters.result !== "allowed" &&
      from < since &&
      now - since > (KEPT_DAYS - 1) * DAY_MS
    ) {
      gone = t("accessLog.gone", {
        date: timesOf(wording).date(page.data.deniedSince),
      });
    }
  } else {
    failure = t(
      page.status === "forbidden"
        ? "audit.sideRefused"
        : "shared.apiUnreachableBody",
      { subject: t("accessLog.subject") },
    );
  }

  return (
    <SettingsScreen>
      <section
        aria-label={t("accessLog.title")}
        data-wide=""
        className="flex w-full flex-col gap-8"
      >
        <div data-page-head="" className="flex items-center gap-3">
          <h1 className="screen-title">{t("accessLog.title")}</h1>
        </div>
        <AccessLog
          key={org}
          org={org}
          filters={filters}
          query={query}
          people={choicesOf(t, members, registered, agents)}
          peopleUnread={[members, registered, agents].some(
            (read) => read.status !== "ok",
          )}
          automatic={
            page.status === "ok" ? page.data.automaticCount : undefined
          }
          gone={gone}
          failure={failure}
          lines={
            page.status === "ok"
              ? {
                  rows: rowsOf(page.data.lines, name, wording),
                  next: page.data.nextPageToken,
                  notices: noticesOf(page.data, t),
                }
              : undefined
          }
        />
      </section>
    </SettingsScreen>
  );
}
