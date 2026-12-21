import Link from "next/link";

import type { Locale } from "@/lib/locale";

/** Each link's name and address in each language: the Korean pages are
 *  linked from a page served in Korean. */
const LINKS: Record<Locale, { href: string; label: string }[]> = {
  en: [
    { href: "/privacy", label: "Privacy" },
    { href: "/terms", label: "Terms" },
  ],
  ko: [
    { href: "/privacy/ko", label: "개인정보" },
    { href: "/terms/ko", label: "약관" },
  ],
};

/**
 * The privacy page and the terms, linked from every footer a visitor
 * signs in or downloads from (the landing's and the sign-in pages'),
 * and, where `abuse` names it, the way to report abuse.
 */
export function LegalLinks({
  locale,
  className,
  abuse,
}: {
  locale: Locale;
  className: string;
  abuse?: string;
}) {
  return (
    <nav
      aria-label={locale === "ko" ? "법적 고지" : "Legal"}
      className="flex flex-wrap gap-x-5 gap-y-1"
    >
      {LINKS[locale].map((link) => (
        <Link key={link.href} href={link.href} className={className}>
          {link.label}
        </Link>
      ))}
      {abuse !== undefined && (
        <Link href="/abuse" className={className}>
          {abuse}
        </Link>
      )}
    </nav>
  );
}
