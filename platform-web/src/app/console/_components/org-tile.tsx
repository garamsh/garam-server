import { Building2 } from "lucide-react";

import { orgColor } from "@garam/design/lib/org-color";
import { cn } from "@garam/design/lib/class-names";

/**
 * What an organization's tile shows: the first letter of its name's
 * first word and of its last, so "ui-review" and "ui-review-2" read
 * apart; one letter for a one-word name, or for one in Hangul, two of
 * which do not fit the tile.
 */
function initial(name: string): string {
  const words = name
    .trim()
    .split(/[\s_-]+/u)
    .filter(Boolean);
  const first = (word: string | undefined) =>
    Array.from(word ?? "")[0]?.toUpperCase() ?? "";
  const letters =
    words.length > 1 && !/^\p{Script=Hangul}/u.test(words[0])
      ? first(words[0]) + first(words.at(-1))
      : first(words[0]);
  return letters || "?";
}

/** An organization's tile: its initial, or a building for none. */
export function OrgTile({
  name,
  org,
  size,
}: {
  name?: string;
  /** The organization's identifier, which its tint is picked from. */
  org?: string;
  size: "lg" | "md" | "sm";
}) {
  return (
    <span
      aria-hidden
      className={cn(
        "flex aspect-square shrink-0 items-center justify-center rounded-md text-xs font-semibold",
        size === "lg"
          ? "size-9 rounded-xl text-sm"
          : size === "md"
            ? "size-6"
            : "size-5",
        org ? orgColor(org) : "bg-sidebar-accent text-sidebar-foreground",
      )}
    >
      {name ? initial(name) : <Building2 className="size-4" />}
    </span>
  );
}
