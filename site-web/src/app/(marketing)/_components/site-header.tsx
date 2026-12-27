import Link from "next/link";

import { Button } from "@garam/design/ui/button";

import type { Locale } from "@/lib/locale";

import { HomeLink } from "./home-link";
import { LanguageSwitch } from "./language-switch";

/**
 * The public pages' sticky bar: the brand, the other language and the way
 * in. Sign in is
 * the one way to the console for someone not signed in, so it is not
 * offered again as "Open the console" (ADR-0358), and Download is the
 * page's own button rather than a second link here. The link is 36px
 * tall, 44px on a phone.
 */
export function SiteHeader({
  locale,
  address,
}: {
  locale: Locale;
  address: Locale | null;
}) {
  return (
    <header className="sticky top-0 z-10 border-b border-border/60 bg-background/80 backdrop-blur">
      <div className="mx-auto flex h-14 w-full max-w-shell items-center gap-2 px-6">
        <HomeLink address={address} className="text-[1.4rem]" />
        <LanguageSwitch locale={locale} />
        <Button
          asChild
          variant="ghost"
          className="h-9 px-3 text-sm max-sm:h-11 pointer-coarse:h-11"
        >
          <Link href="/login">{locale === "ko" ? "로그인" : "Sign in"}</Link>
        </Button>
      </div>
    </header>
  );
}
