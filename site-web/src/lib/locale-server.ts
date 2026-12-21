import "server-only";

import { headers } from "next/headers";

import { browserLocale, isLocale, LOCALE_HEADER, type Locale } from "./locale";

/**
 * The language of the request being served: what `proxy` resolved for
 * its path, else the browser's.
 */
export async function readLocale(): Promise<Locale> {
  const sent = await headers();
  const resolved = sent.get(LOCALE_HEADER);
  return isLocale(resolved)
    ? resolved
    : browserLocale(sent.get("accept-language"));
}
