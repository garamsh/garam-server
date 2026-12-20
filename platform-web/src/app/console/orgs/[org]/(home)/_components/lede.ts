import type { Translate } from "@/lib/messages";

/** A thing the lede names, linked to its page. */
export type LedeLink = { text: string; href: string };

/** The lede, in order: plain text and linked names. */
export type LedePart = string | LedeLink;

/** How many names one sentence lists before it counts the rest. */
const NAMED = 3;

/** "A", "A and B", "A, B and C", "A, B, C and 2 more". */
function names(t: Translate, links: readonly LedeLink[]): LedePart[] {
  const shown = links.slice(0, NAMED);
  const more = links.length - shown.length;
  const tail: LedePart[] =
    more > 0 ? [t("home.lede.more", { count: more })] : [];
  const items: LedePart[] = [...shown, ...tail];
  return items.flatMap((item, index) => {
    if (index === 0) return [item];
    return [index === items.length - 1 ? t("home.lede.and") : ", ", item];
  });
}

/**
 * A sentence of the catalogue with the linked `{names}` set into it: the
 * word order is the language's, so the slot sits where it reads.
 */
function around(
  t: Translate,
  key: "home.lede.groups" | "home.lede.oneFailing" | "home.lede.manyFailing",
  parts: readonly LedePart[],
): LedePart[] {
  const [before = "", after = ""] = t(key, { names: "{names}" }).split(
    "{names}",
  );
  return [before, ...parts, after].filter((part) => part !== "");
}

/**
 * The sentence Home opens with, generated from what it read
 * (ADR-0113). Each part it could not read is left out rather than
 * guessed: `teams` and `attention` are null where their reads failed.
 * Nothing is ever waiting on anyone yet, since garam has no work items.
 */
export function homeLede(
  t: Translate,
  {
    teams,
    attention,
  }: {
    /** The caller's teams. */
    teams: readonly LedeLink[] | null;
    /** What the caller can read that is failing. */
    attention: readonly LedeLink[] | null;
  },
): LedePart[] {
  const parts: LedePart[] = [t("home.lede.nothing")];
  if (teams !== null) {
    parts.push(
      " ",
      ...(teams.length === 0
        ? [t("home.lede.noGroup")]
        : around(t, "home.lede.groups", names(t, teams))),
    );
  }
  if (attention !== null) {
    parts.push(
      " ",
      ...(attention.length === 0
        ? [t("home.lede.noFailing")]
        : attention.length === 1
          ? around(t, "home.lede.oneFailing", [attention[0]])
          : around(t, "home.lede.manyFailing", names(t, attention))),
    );
  }
  return parts;
}
