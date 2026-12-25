/** The languages the site words itself in. */
export const LOCALES = ["en", "ko"] as const;
export type Locale = (typeof LOCALES)[number];

/**
 * The request header `proxy` sets to the language a page is served in,
 * which the root layout reads for `<html lang>`.
 */
export const LOCALE_HEADER = "x-garam-locale";

/** Whether a value is one of the languages the site speaks. */
export function isLocale(value: string | null | undefined): value is Locale {
  return LOCALES.some((locale) => locale === value);
}

/**
 * The browser's language: the first `Accept-Language` entry naming
 * Korean or English, else English (ADR-0361). It is the console's rule
 * without its cookie, which the console's origin holds and this one
 * never reads (ADR-0131).
 */
export function browserLocale(acceptLanguage: string | null): Locale {
  for (const entry of (acceptLanguage ?? "").split(",")) {
    const tag = entry.split(";")[0]?.trim().toLowerCase() ?? "";
    if (tag === "ko" || tag.startsWith("ko-")) return "ko";
    if (tag === "en" || tag.startsWith("en-")) return "en";
  }
  return "en";
}

/**
 * The language a path is served in. The privacy page and the terms, and
 * their other versions at `/previous` and `/upcoming` below each, are
 * written once per language, each at its own address, and `/abuse` in
 * English alone, so their language is the address's; every other page
 * follows the browser.
 */
export function localeOfPath(
  pathname: string,
  acceptLanguage: string | null,
): Locale {
  const page = pathname.replace(/\/(previous|upcoming)$/, "");
  if (page === "/privacy/ko" || page === "/terms/ko") return "ko";
  if (page === "/privacy" || page === "/terms" || pathname === "/abuse")
    return "en";
  return browserLocale(acceptLanguage);
}
