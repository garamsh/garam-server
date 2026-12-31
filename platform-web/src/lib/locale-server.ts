import "server-only";

import { cookies, headers } from "next/headers";

import { RETURN_PATH_HEADER } from "@garam/platform-sdk-ts/return-path";

import {
  LOCALE_COOKIE,
  isConsoleScreen,
  resolveConsoleLocale,
  resolveLocale,
  type Locale,
} from "./locale";

/**
 * The two languages a request may be answered in: the app's screens
 * follow the person's choice and then the browser (ADR-0256), the
 * console's the choice and then English. `path` is the address asked
 * for, where the proxy said it.
 */
export async function readLocales(): Promise<{
  app: Locale;
  console: Locale;
  path: string | null;
}> {
  const [jar, sent] = await Promise.all([cookies(), headers()]);
  const choice = jar.get(LOCALE_COOKIE)?.value;
  return {
    app: resolveLocale(choice, sent.get("accept-language")),
    console: resolveConsoleLocale(choice),
    path: sent.get(RETURN_PATH_HEADER),
  };
}

/** The language of the request being served. */
export async function readLocale(): Promise<Locale> {
  const { app, console, path } = await readLocales();
  return isConsoleScreen(path) ? console : app;
}
