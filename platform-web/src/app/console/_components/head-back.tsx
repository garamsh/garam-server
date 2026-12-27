import { ChevronLeft } from "lucide-react";

import { cn } from "@garam/design/lib/class-names";
import { Button } from "@garam/design/ui/button";

import { IntentLink } from "./intent-link";

/**
 * The way back to the list, first in the head of what a phone shows
 * alone; a wider window shows the list beside it and no way back.
 */
export function HeadBack({
  label,
  className,
  ...to
}: {
  label: string;
  className?: string;
} & ({ href: string } | { back: () => void; autoFocus?: boolean })) {
  const arrow = <ChevronLeft className="size-5" />;
  const shape = {
    variant: "ghost",
    size: "icon",
    className: cn("size-11 md:hidden", className),
  } as const;
  return "href" in to ? (
    <Button asChild {...shape}>
      <IntentLink href={to.href} aria-label={label}>
        {arrow}
      </IntentLink>
    </Button>
  ) : (
    <Button
      {...shape}
      aria-label={label}
      autoFocus={to.autoFocus}
      onClick={to.back}
    >
      {arrow}
    </Button>
  );
}
