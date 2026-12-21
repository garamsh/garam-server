import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

import type { Locale } from "@/lib/locale";

import { LegalLinks } from "../../_components/legal-links";

const FOOTER_LINK =
  "inline-flex items-center text-sm text-muted-foreground transition-colors hover:text-foreground pointer-coarse:min-h-11";

/**
 * Closes the public pages in one row: the brand, then the privacy page,
 * the terms and where to report abuse. The ways in are the header's and
 * the page's own, so the footer does not list them again.
 */
export function SiteFooter({ locale }: { locale: Locale }) {
  return (
    <footer className="border-t border-border/60">
      <div className="mx-auto flex w-full max-w-shell flex-wrap items-center justify-between gap-x-8 gap-y-3 px-6 py-8">
        <BrandMark
          linkComponent={Link}
          className="text-[1.4rem] text-muted-foreground"
        />
        <LegalLinks
          locale={locale}
          className={FOOTER_LINK}
          abuse={locale === "ko" ? "악용 신고" : "Report abuse"}
        />
      </div>
    </footer>
  );
}
