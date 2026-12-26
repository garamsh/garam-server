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

/** The nearest page holding access of its own, from `from` upwards. */
export function holderOf(
  wires: WirePage[],
  from: string | null | undefined,
): string | undefined {
  let wire = wires.find((w) => w.id === from);
  while (wire && !wire.access.own) {
    const { parent } = wire;
    wire = wires.find((w) => w.id === parent);
  }
  return wire?.id;
}

/**
 * The access of the page `id` names, once read. Only the page on screen
 * and the one its access comes from are asked for: a list of pages says
 * which hold their own (`access.own`), and that is what a row shows.
 * `wires` changing reads it again.
 */
export function useOwnAccess(
  port: WebCoworkPort,
  id: string | undefined,
  wires: WirePage[],
): Record<string, OwnAccess> {
  const [read, setRead] = useState<Record<string, OwnAccess>>({});
  useEffect(() => {
    if (!id) return;
    let going = true;
    port.sharing(id).then(
      (sharing) => {
        if (going) setRead({ [id]: accessOf(sharing) });
      },
      // One that could not be read is left out.
      () => {
        if (going) setRead({});
      },
    );
    return () => {
      going = false;
    };
  }, [port, id, wires]);
  return read;
}
