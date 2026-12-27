import "server-only";

import { headers } from "next/headers";

import {
  ADDRESS_LOCALE_HEADER,
  browserLocale,
  isLocale,
  LOCALE_HEADER,
  type Locale,
} from "./locale";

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

/** The language the request's address names, as `/ko` does, or nothing
 *  where the address follows the browser. */
export async function readAddressLocale(): Promise<Locale | null> {
  const named = (await headers()).get(ADDRESS_LOCALE_HEADER);
  return isLocale(named) ? named : null;
}
