/** The languages the site words itself in. */
export const LOCALES = ["en", "ko"] as const;
export type Locale = (typeof LOCALES)[number];

/**
 * The request header `proxy` sets to the language a page is served in,
 * which the root layout reads for `<html lang>`.
 */
export const LOCALE_HEADER = "x-garam-locale";

/**
 * The request header `proxy` sets to the language an address names, as
 * `/ko` does. It is absent at an address that follows the browser.
 */
export const ADDRESS_LOCALE_HEADER = "x-garam-address-locale";

/**
 * The pages that also have an address of their own per language, `/en…`
 * and `/ko…` (ADR-0443). Sign-in, registration and `/abuse` do not.
 */
export const LANGUAGE_PAGES = ["/", "/download"] as const;
export type LanguagePage = (typeof LANGUAGE_PAGES)[number];

/** A language page's address in one language, or, with none named, the
 *  address that follows the browser. */
export function languageAddress(
  page: LanguagePage,
  locale: Locale | null,
): string {
  if (locale === null) return page;
  return page === "/" ? `/${locale}` : `/${locale}${page}`;
}

/** The language and the page an address such as `/ko/download` names. */
export function namedAddress(
  pathname: string,
): { locale: Locale; page: LanguagePage } | null {
  for (const locale of LOCALES) {
    for (const page of LANGUAGE_PAGES) {
      if (pathname === languageAddress(page, locale)) return { locale, page };
    }
  }
  return null;
}

/**
 * The addresses a path's `hreflang` names, the path's own among them,
 * or nothing where a page has one address. `x-default` is the address
 * that follows the browser, and English for the privacy page, the
 * terms and the help page, which have none.
 */
export function languagesOf(
  path: string,
): Record<Locale | "x-default", string> | undefined {
  const legal =
    /^\/(privacy|terms|help)(?:\/ko)?(\/previous|\/upcoming|\/\d{4}-\d\d-\d\d)?$/.exec(
      path,
    );
  if (legal) {
    const [, name, version = ""] = legal;
    const en = `/${name}${version}`;
    return { en, ko: `/${name}/ko${version}`, "x-default": en };
  }
  const asked = namedAddress(path)?.page ?? path;
  const page = LANGUAGE_PAGES.find((known) => known === asked);
  if (page === undefined) return undefined;
  return {
    en: languageAddress(page, "en"),
    ko: languageAddress(page, "ko"),
    "x-default": page,
  };
}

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
 * The language a path is served in. `/en…` and `/ko…` name theirs. The
 * privacy page and the terms, and their other versions at `/previous`,
 * `/upcoming` and a day below each, and the help page are written once
 * per language, each at its own address, and `/abuse` in English alone,
 * so their language is the address's too; every other page follows the
 * browser.
 */
export function localeOfPath(
  pathname: string,
  acceptLanguage: string | null,
): Locale {
  const named = namedAddress(pathname);
  if (named) return named.locale;
  const page = pathname.replace(/\/(previous|upcoming|\d{4}-\d\d-\d\d)$/, "");
  if (page === "/privacy/ko" || page === "/terms/ko") return "ko";
  if (pathname === "/help/ko") return "ko";
  if (pathname === "/help") return "en";
  if (page === "/privacy" || page === "/terms" || pathname === "/abuse")
    return "en";
  return browserLocale(acceptLanguage);
}
