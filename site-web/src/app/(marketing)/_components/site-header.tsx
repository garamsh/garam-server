import Link from "next/link";

import { languageAddress, type Locale } from "@/lib/locale";

import { HeaderDownload } from "./header-download";
import { HomeLink } from "./home-link";

/**
 * The public pages' sticky bar: the brand, the way in and the download
 * (ADR-0454). Sign in is the one way to the console for someone not
 * signed in, so it is not offered again as "Open the console"
 * (ADR-0358).
 */
export function SiteHeader({
  locale,
  address,
}: {
  locale: Locale;
  address: Locale | null;
}) {
  return (
    <header className="sticky top-0 z-20 h-(--site-head-height) bg-[var(--site-head,var(--background))]">
      <div className="mx-auto flex h-full w-(--site-wrap) items-center gap-7">
        <span className="mr-auto">
          <HomeLink address={address} className="min-h-11 text-[1.75rem]" />
        </span>
        <Link
          href="/login"
          className="inline-flex h-11 items-center rounded-md text-base font-medium focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-ring"
        >
          {locale === "ko" ? "로그인" : "Sign in"}
        </Link>
        <HeaderDownload
          href={languageAddress("/download", address)}
          label={locale === "ko" ? "내려받기" : "Download"}
        />
      </div>
    </header>
  );
}
