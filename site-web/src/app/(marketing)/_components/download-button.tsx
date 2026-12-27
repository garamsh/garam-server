import { ArrowDownToLine } from "lucide-react";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import { cn } from "@garam/design/lib/class-names";

/** The public pages' one primary action: the way to the download page. */
export function DownloadButton({
  href,
  label,
  className,
}: {
  href: string;
  label: string;
  className?: string;
}) {
  return (
    <Button
      asChild
      size="lg"
      className={cn(
        "h-[54px] gap-2.5 rounded-[12px] px-[26px] text-[17px] font-semibold [&_svg:not([class*='size-'])]:size-5",
        className,
      )}
    >
      <Link href={href}>
        <ArrowDownToLine aria-hidden />
        {label}
      </Link>
    </Button>
  );
}
