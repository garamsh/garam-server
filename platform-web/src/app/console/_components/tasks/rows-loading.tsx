"use client";

import { cn } from "@garam/design/lib/class-names";
import { Skeleton } from "@garam/design/ui/skeleton";

import { useTranslator } from "@/lib/messages/locale-context";

// Bars of unlike length, so that a column of them reads as text.
const WIDTHS = ["w-3/4", "w-1/2", "w-2/3"];

/** Rows shaped like a list's, shown until the list is read. */
export function RowsLoading() {
  const t = useTranslator();
  return (
    <div role="status" aria-busy className="flex flex-col px-3">
      <span className="sr-only">{t("console.loading")}</span>
      {WIDTHS.map((width) => (
        <div key={width} className="flex min-h-15.5 items-center gap-3">
          <Skeleton className="size-9 shrink-0 rounded-full" />
          <Skeleton className={cn("h-3", width)} />
        </div>
      ))}
    </div>
  );
}
