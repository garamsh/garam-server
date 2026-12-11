import { z } from "zod";

/** The order of the sidebar's menu, and which entries are left out. */
export type MenuPrefs = {
  order: readonly string[];
  hidden: readonly string[];
};

/** Where this browser keeps the menu's order and hidden entries. */
export const MENU_PREFS_KEY = "garam-console-menu";

const stored = z.object({
  order: z.array(z.string()),
  hidden: z.array(z.string()),
});

function parseJson(raw: string): unknown {
  try {
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

/**
 * The stored preferences over the entries `ids` names. An entry the
 * stored order does not hold follows the ones it does, and anything
 * unreadable is the order as `ids` gives it with nothing hidden.
 */
export function parseMenuPrefs(
  raw: string | null,
  ids: readonly string[],
): MenuPrefs {
  const parsed = stored.safeParse(raw === null ? null : parseJson(raw));
  if (!parsed.success) return { order: ids, hidden: [] };
  const order = parsed.data.order.filter((id) => ids.includes(id));
  return {
    order: [...new Set([...order, ...ids])],
    hidden: parsed.data.hidden.filter((id) => ids.includes(id)),
  };
}

/** `order` with `id` moved to the position `to`, kept within the list. */
export function moveEntry(
  order: readonly string[],
  id: string,
  to: number,
): readonly string[] {
  if (!order.includes(id)) return order;
  const rest = order.filter((other) => other !== id);
  const at = Math.max(0, Math.min(to, rest.length));
  return [...rest.slice(0, at), id, ...rest.slice(at)];
}
