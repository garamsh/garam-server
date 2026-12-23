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
  if (wires.find((w) => w.id === id)?.access.own) {
    const narrowed = async (at: string | null | undefined) => {
      if (!at) return false;
      const sharing = await port.sharing(at);
      return sharing.listedOnly || !!sharing.listedAbove;
    };
    try {
      // A page's own narrowing goes with it; one from above does not.
      if ((await port.sharing(id)).listedOnly) return false;
      return (await narrowed(pages[id]?.parent)) !== (await narrowed(parent));
    } catch {
      return false;
    }
  }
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
