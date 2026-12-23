// A list of every organization read with those asked for again, each
// read alone until the list holds it (ADR-0395 decision 7).
import type { ListHow } from "@/features/orgs";

type Page = ListHow & { nextPageToken?: string };

/** An organization whose part the list is without. */
export type Missed = { org: string; name: string };

// Up to `count` pages of the list, or of `org`'s alone.
async function pagesOf<P extends Page>(
  read: (token?: string, org?: string) => Promise<P>,
  count: number,
  org?: string,
) {
  const pages = [await read(undefined, org)];
  let token = pages[0].nextPageToken;
  while (token !== undefined && pages.length < count) {
    const page = await read(token, org);
    pages.push(page);
    token = page.nextPageToken;
  }
  return pages;
}

const unread = (page: Page) =>
  (page.orgs ?? []).filter((one) => one.state !== "read");

/** The organizations a page of the list is without. */
export const without = (page: Page): Missed[] =>
  unread(page).map(({ org, name }) => ({ org, name }));

/**
 * Up to `count` pages of a list of every organization, and of each of
 * `asked` that it is without, read alone.
 */
export async function readEveryOrg<P extends Page>(
  read: (token?: string, org?: string) => Promise<P>,
  count: number,
  asked: ReadonlySet<string>,
) {
  const pages = await pagesOf(read, count);
  const last = pages[pages.length - 1];
  // The last page says who the list is without. An earlier page without
  // one that a later page has leaves its rows out of the server's order.
  const missed = new Map(without(last).map((one) => [one.org, one.name]));
  const parts = await Promise.all(
    [...missed.keys()]
      .filter((org) => asked.has(org))
      .map(async (org) => {
        try {
          const alone = await pagesOf(read, count, org);
          return alone.some((page) => unread(page).length > 0)
            ? undefined
            : { org, pages: alone };
        } catch {
          // It stays said as unread, and the rest of the list stands.
          return undefined;
        }
      }),
  );
  const alone = parts.filter((part) => part !== undefined);
  for (const part of alone) missed.delete(part.org);
  return {
    pages,
    alone,
    /** Whether a page was without one, so that the order is to be made. */
    gapped: pages.some((page) => unread(page).length > 0),
    missed: [...missed].map(([org, name]): Missed => ({ org, name })),
    /** Whether what is of no organization of the person's was not read. */
    outside: pages.some(
      (page) => page.outsideOrgs !== undefined && page.outsideOrgs !== "read",
    ),
    more: [pages, ...alone.map((part) => part.pages)].some(
      (list) => list[list.length - 1].nextPageToken !== undefined,
    ),
  };
}

/**
 * The rows of the list and of those read alone, one of each, in `order`
 * where `gapped`: the server's own order stands otherwise.
 */
export function merged<T>(
  rows: T[],
  alone: T[],
  key: (row: T) => string,
  order: (a: T, b: T) => number,
  gapped: boolean,
): T[] {
  if (!gapped) return rows;
  const all = new Map([...rows, ...alone].map((row) => [key(row), row]));
  return [...all.values()].sort(order);
}
