import Link from "next/link";

import { cn } from "@garam/design/lib/utils";

/** What the Members page can be narrowed to by one chip. */
export type MemberKind = "all" | "people" | "bots" | "invited";

export const MEMBER_KINDS: readonly MemberKind[] = [
  "all",
  "people",
  "bots",
  "invited",
];

/** The kind a query value names; anything else is all. */
export function kindOf(value: string | undefined): MemberKind {
  return MEMBER_KINDS.find((kind) => kind === value) ?? "all";
}

/**
 * The chips that narrow the list to people, bots or the invited. Only
 * the chosen one is filled; each is a link, so a filtered list can be
 * shared, and the team and role filters stay as they are.
 */
export function KindChips({
  label,
  chosen,
  chips,
  keep,
}: {
  label: string;
  chosen: MemberKind;
  chips: readonly { kind: MemberKind; label: string; count: number | null }[];
  /** The other query values the link keeps. */
  keep: Record<string, string>;
}) {
  return (
    <nav aria-label={label} className="flex flex-wrap gap-2">
      {chips.map((chip) => {
        const query = new URLSearchParams(
          Object.entries(keep).filter(([, value]) => value !== ""),
        );
        if (chip.kind !== "all") query.set("kind", chip.kind);
        const search = query.toString();
        const on = chip.kind === chosen;
        return (
          <Link
            key={chip.kind}
            href={search ? `?${search}` : "?"}
            aria-current={on ? "page" : undefined}
            className={cn(
              "inline-flex h-7 items-center gap-1.5 rounded-full border px-3 text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
              on
                ? "border-primary bg-primary text-primary-foreground"
                : "text-muted-foreground hover:bg-accent hover:text-foreground",
            )}
          >
            {chip.label}
            {chip.count !== null && (
              <span className="tabular-nums opacity-70">{chip.count}</span>
            )}
          </Link>
        );
      })}
    </nav>
  );
}
