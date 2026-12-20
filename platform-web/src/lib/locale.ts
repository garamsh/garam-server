/** The languages the console words itself in. */
export const LOCALES = ["en", "ko"] as const;
export type Locale = (typeof LOCALES)[number];

/** The cookie holding the language a person chose. */
export const LOCALE_COOKIE = "garam-locale";

/** The choice that leaves the language to the browser: no cookie. */
export const LOCALE_SYSTEM = "system";

/** Whether a value is one of the languages the console speaks. */
export function isLocale(value: string | null | undefined): value is Locale {
  return LOCALES.some((locale) => locale === value);
}

/**
 * The language of a request: the person's own choice (the cookie) where
 * they made one, else the first `Accept-Language` entry naming Korean or
 * English, else English. Korean and English are equally first-class
 * (web-app.md §Visual system), so neither is the other's fallback beyond
 * a request that names neither.
 */
export function resolveLocale(
  choice: string | null | undefined,
  acceptLanguage: string | null,
): Locale {
  if (isLocale(choice)) return choice;
  for (const entry of (acceptLanguage ?? "").split(",")) {
    const tag = entry.split(";")[0]?.trim().toLowerCase() ?? "";
    if (tag === "ko" || tag.startsWith("ko-")) return "ko";
    if (tag === "en" || tag.startsWith("en-")) return "en";
  }
  return "en";
}
