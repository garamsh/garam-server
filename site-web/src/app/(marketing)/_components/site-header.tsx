import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";
import { Button } from "@garam/design/ui/button";

import type { Locale } from "@/lib/locale";

/**
 * The public pages' sticky bar: the brand and the way in. Sign in is
 * the one way to the console for someone not signed in, so it is not
 * offered again as "Open the console" (ADR-0358), and Download is the
 * page's own button rather than a second link here. The link is 36px
 * tall, 44px on a phone.
 */
export function SiteHeader({ locale }: { locale: Locale }) {
  return (
    <header className="sticky top-0 z-10 border-b border-border/60 bg-background/80 backdrop-blur">
      <div className="mx-auto flex h-14 w-full max-w-shell items-center gap-6 px-6">
        <BrandMark linkComponent={Link} className="text-[1.4rem]" />
        <Button
          asChild
          variant="ghost"
          className="ml-auto h-9 px-3 text-sm max-sm:h-11 pointer-coarse:h-11"
        >
          <Link href="/login">{locale === "ko" ? "로그인" : "Sign in"}</Link>
        </Button>
      </div>
    </header>
  );
}
