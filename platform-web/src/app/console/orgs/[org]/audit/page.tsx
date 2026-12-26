import type { Metadata } from "next";

import {
  getOrg,
  listAuditRecords,
  lookupBotAccess,
  lookupOrgEvents,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { SettingsScreen } from "../../../_components/settings/screen";
import {
  eventEntries,
  openingEntries,
  readNames,
  readWording,
  recordEntries,
} from "./_components/access-rows";
import { AccessScreen } from "./_components/access-screen";
import type { Side } from "./_components/entry";
import { sideFailure } from "./_components/side-failure";

/** Head metadata for the audit route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("audit.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The organization's access log (ADR-0176, ADR-0282). Each list is
 * garam's to answer, and a refusal is said and never shown as an empty
 * list. The organization is read for itself, so one the caller cannot
 * read answers 404 (ADR-0011).
 */
export default async function AuditPage({ params }: Params) {
  const { org } = await params;
  const [wording, , openings, records, events] = await Promise.all([
    readWording(),
    getOrg(org),
    lookupBotAccess(org),
    listAuditRecords(org),
    lookupOrgEvents(org),
  ]);
  const { t } = wording;

  const recordSide: Side =
    records.status === "ok"
      ? {
          entries: recordEntries(
            records.data.records,
            await readNames(org, records.data.records, t),
            wording,
          ),
          next: records.data.nextPageToken,
        }
      : { entries: [], failure: sideFailure(t, "records", records.status) };
  const eventSide: Side =
    events.status === "ok"
      ? {
          entries: eventEntries(events.data.events, wording),
          next: events.data.nextPageToken,
        }
      : { entries: [], failure: sideFailure(t, "events", events.status) };

  return (
    <SettingsScreen>
      <AccessScreen
        key={org}
        org={org}
        openings={
          openings.status === "ok"
            ? openingEntries(openings.data.entries, wording)
            : undefined
        }
        openingsFailure={
          openings.status === "ok"
            ? undefined
            : sideFailure(t, "openings", openings.status)
        }
        records={recordSide}
        events={eventSide}
      />
    </SettingsScreen>
  );
}
