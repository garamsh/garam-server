import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";
import { Button } from "@garam/design/ui/button";

/**
 * The public pages' sticky bar: the brand and the ways in. Sign in is
 * the one way to the console for someone not signed in, so it is not
 * offered again as "Open the console" (ADR-0358); a link is 40px tall
 * on a phone.
 */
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
            className="max-sm:h-10 pointer-coarse:h-10"
          >
            <Link href="/download">Download</Link>
          </Button>
          <Button
            asChild
            variant="ghost"
            size="sm"
            className="max-sm:h-10 pointer-coarse:h-10"
          >
            <Link href="/login">Sign in</Link>
          </Button>
        </div>
      </div>
    </header>
  );
}
