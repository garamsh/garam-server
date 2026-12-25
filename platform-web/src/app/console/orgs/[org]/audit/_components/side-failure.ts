import type { Translate } from "@/lib/messages";

import type { SideName } from "./entry";

/** Says which of the lists garam refused or never answered. */
export function sideFailure(
  t: Translate,
  side: SideName | "openings",
  status: "forbidden" | "unreachable",
): string {
  const subject = t(
    side === "records"
      ? "audit.subject"
      : side === "events"
        ? "audit.eventsSubject"
        : "audit.openingsSubject",
  );
  return t(
    status === "unreachable"
      ? "shared.apiUnreachableBody"
      : "shared.cannotView",
    { subject },
  );
}
