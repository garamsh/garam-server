import type { Page } from "@garam/design/cowork/port/model.ts";
import { useEffect, useState } from "react";

import type { CoworkSharing } from "@/features/orgs";
import type { WebCoworkPort, WirePage } from "@/features/orgs/actions";

/** Who reaches a page by access of its own, as the screens hold it. */
export type OwnAccess = Pick<Page, "share" | "restricted">;

export function accessOf(sharing: CoworkSharing): OwnAccess {
  if (sharing.shares.length === 0 && !sharing.listedOnly) return {};
  return {
    share: sharing.shares.map((s) => ({ who: s.recipient, role: s.role })),
    restricted: sharing.listedOnly,
  };
}

/**
 * The access of every page that holds its own, by ID. A list of pages
 * only says which do, so each of those is asked for. One that could
 * not be read is left out.
 */
export function useOwnAccess(
  port: WebCoworkPort,
  wires: WirePage[],
): Record<string, OwnAccess> {
  const [read, setRead] = useState<Record<string, OwnAccess>>({});
  useEffect(() => {
    let going = true;
    const own = wires.filter((w) => w.access.own);
    void Promise.all(
      own.map(async ({ id }) => {
        try {
          return [[id, accessOf(await port.sharing(id))] as const];
        } catch {
          return [];
        }
      }),
    ).then((found) => {
      if (going) setRead(Object.fromEntries(found.flat()));
    });
    return () => {
      going = false;
    };
  }, [port, wires]);
  return read;
}
