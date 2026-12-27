import Link from "next/link";

import type { Locale } from "@/lib/locale";

/** Each link's name and address in each language: the Korean pages are
 *  linked from a page served in Korean. */
const LINKS: Record<Locale, { href: string; label: string; name: string }[]> = {
  en: [
    { href: "/privacy", label: "Privacy", name: "Privacy" },
    { href: "/terms", label: "Terms", name: "Terms" },
  ],
  ko: [
    { href: "/privacy/ko", label: "개인정보", name: "개인정보 처리방침" },
    { href: "/terms/ko", label: "약관", name: "이용약관" },
  ],
};

/**
 * The privacy page and the terms, linked from every footer a visitor
 * signs in or downloads from (the landing's and the sign-in pages'),
 * and, where `abuse` names it, the way to report abuse. `full` is the
 * column form: each page by its whole name, one under the other, the
 * terms first.
 */
export function LegalLinks({
  locale,
  className,
  abuse,
  full = false,
}: {
  locale: Locale;
  className: string;
  abuse?: string;
  full?: boolean;
}) {
  const links = full ? [...LINKS[locale]].reverse() : LINKS[locale];
  return (
    <nav
      aria-label={locale === "ko" ? "법적 고지" : "Legal"}
      className={full ? undefined : "flex flex-wrap gap-x-5 gap-y-1"}
    >
      {links.map((link) => (
        <Link key={link.href} href={link.href} className={className}>
          {full ? link.name : link.label}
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
