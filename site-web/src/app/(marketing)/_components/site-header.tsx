import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";
import { Button } from "@garam/design/ui/button";

/** The public pages' sticky bar: the brand and the ways in. */
export function SiteHeader() {
  return (
    <header className="sticky top-0 z-10 border-b border-border/60 bg-background/80 backdrop-blur">
      <div className="mx-auto flex w-full max-w-shell items-center gap-6 px-6 py-3.5">
        <BrandMark linkComponent={Link} />
        <div className="ml-auto flex items-center gap-1.5">
          <Button
            asChild
            variant="ghost"
            size="sm"
            className="pointer-coarse:h-10"
          >
            <Link href="/download">Download</Link>
          </Button>
          <Button
            asChild
            variant="ghost"
            size="sm"
            className="pointer-coarse:h-10"
          >
            <Link href="/login">Sign in</Link>
          </Button>
          {/* A document navigation: `/console` is the console's origin
              (ADR-0131), which this app redirects to. Three actions do
              not fit 390px beside the brand, and Sign in reaches the
              console too, so a phone shows the other two. Every action
              here is quiet: the page's own button is the one that
              stands out. */}
          <Button
            asChild
            variant="ghost"
            size="sm"
            className="max-sm:hidden pointer-coarse:h-10"
          >
            <a href="/console">Open the console</a>
          </Button>
        </div>
      </div>
    </header>
  );
}
