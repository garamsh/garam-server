import type { AccessRow } from "@garam/design/settings/access.tsx";

/** A row of the access log, worded on the server. */
export type Entry = AccessRow & {
  /** A connector's own check, folded away until asked. */
  appCheck?: boolean;
};

/** One of the two lists the log's records are mixed from. */
export type Side = {
  entries: readonly Entry[];
  /** Reads the page further back; absent at the end. */
  next?: string;
  failure?: string;
};

export type SideName = "records" | "events";
