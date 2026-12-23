import type { Page } from "@garam/design/cowork/port/model.ts";
import {
  moveChangesAccess,
  type Pages,
} from "@garam/design/cowork/tree/tree.ts";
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

/**
 * Whether moving a page under `parent` changes who may reach it, which
 * takes the grants of the pages it takes its access from before and
 * after. One that keeps its own takes none, and changes only by leaving
 * or entering what a page above narrows.
 */
export async function moveReaches(
  port: WebCoworkPort,
  wires: WirePage[],
  pages: Pages,
  id: string,
  parent: string | null,
  rules: Parameters<typeof moveChangesAccess>[3],
  who: string[],
): Promise<boolean> {
  // What narrows it from above is read of the page itself, as who moves
  // it may not read the page that does.
  try {
    // The nearest page above that would narrow it where it goes.
    const narrowing = async (at: string | null) => {
      if (!at) return undefined;
      const sharing = await port.sharing(at);
      return sharing.listedOnly ? at : sharing.listedAbove;
    };
    if ((await port.sharing(id)).listedAbove !== (await narrowing(parent)))
      return true;
  } catch {
    // What the grants say below stands.
  }
  if (wires.find((w) => w.id === id)?.access.own) return false;
  const read = { ...pages };
  await Promise.all(
    [holderOf(wires, pages[id]?.parent), holderOf(wires, parent)].map(
      async (of) => {
        if (!of || !read[of]) return;
        try {
          const sharing = await port.sharing(of);
          read[of] = {
            ...read[of],
            share: undefined,
            ...accessOf(sharing),
            restrictedBy: sharing.listedAbove,
          };
        } catch {
          // Its row's mark stands: a page with grants nobody read.
        }
      },
    ),
  );
  return moveChangesAccess(read, id, parent, rules, who);
}
