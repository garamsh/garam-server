import Link from "next/link";

import { cn } from "@garam/design/lib/class-names";

export type MembersTab = "members" | "projects";

/**
 * The members screen's two tabs. Each is an address of its own; a count
 * is said only where its list was read.
 */
export function MembersTabs({
  label,
  current,
  tabs,
}: {
  label: string;
  current: MembersTab;
  tabs: readonly {
    value: MembersTab;
    label: string;
    href: string;
    count?: number;
  }[];
}) {
  return (
    <nav
      aria-label={label}
      data-page-tabs=""
      className="-mt-4 flex gap-8 border-b"
    >
      {tabs.map((tab) => (
        <Link
          key={tab.value}
          href={tab.href}
          scroll={false}
          aria-current={tab.value === current ? "page" : undefined}
          className={cn(
            "-mb-px flex h-10 items-center gap-2 border-b-2 border-transparent text-sm text-muted-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring",
            tab.value === current &&
              "border-foreground font-semibold text-foreground",
          )}
        >
          {tab.label}
          {tab.count !== undefined && (
            <span className="text-xs font-normal text-muted-foreground">
              {tab.count}
            </span>
          )}
        </Link>
      ))}
    </nav>
  );
}
