"use server";

import { listAuditRecords, lookupOrgEvents } from "@/features/orgs";

import {
  eventEntries,
  readNames,
  readWording,
  recordEntries,
} from "./access-rows";
import type { Side, SideName } from "./entry";
import { sideFailure } from "./side-failure";

/** The page of one side of the log that `token` reads. */
export async function readOlder(
  org: string,
  side: SideName,
  token: string,
): Promise<Side> {
  const wording = await readWording();
  if (side === "events") {
    const events = await lookupOrgEvents(org, token);
    return events.status === "ok"
      ? {
          entries: eventEntries(events.data.events, wording),
          next: events.data.nextPageToken,
        }
      : {
          entries: [],
          next: token,
          failure: sideFailure(wording.t, side, events.status),
        };
  }
  const records = await listAuditRecords(org, token);
  if (records.status !== "ok") {
    return {
      entries: [],
      next: token,
      failure: sideFailure(wording.t, side, records.status),
    };
  }
  const nameOf = await readNames(org, records.data.records, wording.t);
  return {
    entries: recordEntries(records.data.records, nameOf, wording),
    next: records.data.nextPageToken,
  };
}
