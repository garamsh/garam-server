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

/** The words of one language, as a function of the key. */
export function translator(locale: Locale): Translate {
  const words = CATALOGUE[locale];
  return (key, values = {}) =>
    words[key].replace(/\{(\w+)\}/g, (_, name: string) =>
      String(values[name] ?? ""),
    );
}
