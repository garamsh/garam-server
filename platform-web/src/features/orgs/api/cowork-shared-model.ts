import type { Page } from "@garam/design/cowork/port/model.ts";

import { readBody } from "./cowork-body";
import type { CoworkSharedPage } from "./cowork-sharing";

// A share names no page the reader may look up.
const noTitle = () => "";

/**
 * A page shared with the person in the screens' shape, its lines
 * keeping the IDs of those held from the read before.
 */
export function readSharedLines(wire: CoworkSharedPage, held?: Page): Page {
  return {
    id: wire.share,
    version: wire.version,
    parent: null,
    title: wire.name,
    blocks: readBody(wire.body ?? "", held?.blocks, wire.owner, noTitle),
    values: {},
    valueBy: {},
    sheet: [],
    view: "list",
    collection: false,
    order: 0,
    by: wire.owner,
    at: Date.parse(wire.changedAt),
    ...(wire.commentsState && { commentsState: wire.commentsState }),
  };
}
