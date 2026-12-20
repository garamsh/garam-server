import {
  LOCALE_COOKIE,
  LOCALE_SYSTEM,
  isLocale,
  resolveLocale,
  type Locale,
} from "./locale";

/**
 * The language of the browser a page is drawn in, for the boundary that
 * replaces the root layout and so has no provider: the `garam-locale`
 * cookie, else the browser's own language, else English. Where there is
 * no document (a server render), English.
 */
export function readClientLocale(): Locale {
  if (typeof document === "undefined") return "en";
  return resolveLocale(readLocaleChoice(), navigator.languages.join(","));
}

/**
 * The language this browser chose, or `system` where it chose none and
 * its own language words the console. Read where a document is drawn.
 */
export function readLocaleChoice(): Locale | typeof LOCALE_SYSTEM {
  if (typeof document === "undefined") return LOCALE_SYSTEM;
  const cookie = document.cookie
    .split("; ")
    .find((entry) => entry.startsWith(`${LOCALE_COOKIE}=`))
    ?.slice(LOCALE_COOKIE.length + 1);
  return isLocale(cookie) ? cookie : LOCALE_SYSTEM;
}
