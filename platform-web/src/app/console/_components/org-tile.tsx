import { Building2 } from "lucide-react";

import { cn } from "@garam/design/lib/utils";

/** The first letter of a name, as an organization's tile shows it. */
function initial(name: string): string {
  return Array.from(name.trim())[0]?.toUpperCase() ?? "?";
}

/** An organization's tile: its initial, or a building for none. */
export function OrgTile({
  name,
  size,
}: {
  name?: string;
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
        name
          ? "bg-sidebar-primary text-sidebar-primary-foreground"
          : "bg-sidebar-accent text-sidebar-foreground",
      )}
    >
      {name ? initial(name) : <Building2 className="size-4" />}
    </span>
  );
}
