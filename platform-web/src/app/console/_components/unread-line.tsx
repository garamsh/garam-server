"use client";

import { Button } from "@garam/design/ui/button";
import { cn } from "@garam/design/lib/class-names";
import { TriangleAlert } from "lucide-react";
import Link from "next/link";

/**
 * One quiet line above a list for a part of it that could not be read,
 * with the way to read that part again: a press, or an address that
 * reads it.
 */
export function UnreadLine({
  words,
  retry,
  retryName,
  again,
  disabled = false,
  className,
}: {
  words: string;
  /** What the control says. */
  retry: string;
  /** What it is called where it stands for one of several. */
  retryName?: string;
  again: (() => void) | string;
  disabled?: boolean;
  className?: string;
}) {
  const control = {
    variant: "ghost",
    size: "sm",
    className: "max-md:h-11",
  } as const;
  return (
    <p
      role="status"
      className={cn(
        "mb-1 flex items-center gap-2 rounded-lg border py-1 pr-1 pl-2 text-xs text-muted-foreground",
        className,
      )}
    >
      <TriangleAlert aria-hidden className="size-4 shrink-0 text-warn" />
      <span className="min-w-0 flex-1 break-keep wrap-anywhere">{words}</span>
      {typeof again === "string" ? (
        <Button asChild {...control}>
          <Link href={again} replace scroll={false} aria-label={retryName}>
            {retry}
          </Link>
        </Button>
      ) : (
        <Button
          type="button"
          {...control}
          aria-label={retryName}
          disabled={disabled}
          onClick={again}
        >
          {retry}
        </Button>
      )}
    </p>
  );
}
