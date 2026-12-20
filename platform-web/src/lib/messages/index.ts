import type { Locale } from "@/lib/locale";

import { en, type MessageKey } from "./en";
import { ko } from "./ko";

export type { MessageKey };

const CATALOGUE: Record<Locale, Record<MessageKey, string>> = { en, ko };

/** A word of the language, with its `{name}` slots filled from `values`. */
export type Translate = (
  key: MessageKey,
  values?: Record<string, string | number>,
) => string;

/**
 * The words of one language, as a function of the key. A key with no
 * word in the language (one built at run time, or one a stale client
 * still sends) is answered with the English word, and with the key
 * itself where English has none, so a missing word never throws a page
 * away.
 */
export function translator(locale: Locale): Translate {
  const words: Partial<Record<string, string>> = CATALOGUE[locale];
  const english: Partial<Record<string, string>> = en;
  return (key, values = {}) =>
    (words[key] ?? english[key] ?? key).replace(
      /\{(\w+)\}/g,
      (_, name: string) => String(values[name] ?? ""),
    );
}
