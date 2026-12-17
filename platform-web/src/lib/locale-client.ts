import { LOCALE_COOKIE, resolveLocale, type Locale } from "./locale";

/**
 * The language of the browser a page is drawn in, for the boundary that
 * replaces the root layout and so has no provider: the `garam-locale`
 * cookie, else the browser's own language, else English. Where there is
 * no document (a server render), English.
 */
export function readClientLocale(): Locale {
  if (typeof document === "undefined") return "en";
  const cookie = document.cookie
    .split("; ")
    .find((entry) => entry.startsWith(`${LOCALE_COOKIE}=`))
    ?.slice(LOCALE_COOKIE.length + 1);
  return resolveLocale(cookie, navigator.languages.join(","));
}
