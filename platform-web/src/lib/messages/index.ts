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
      SLOT,
      (_, name: string, particle?: string) => {
        const value = String(values[name] ?? "");
        return particle === undefined ? value : value + josa(value, particle);
      },
    );
}

/**
 * A slot, and the Korean particle written after it in both its forms:
 * `{name}을(를)`, `{role}(으)로`. The catalogue writes both so a reader
 * of the file sees the choice; the page shows the one the word takes.
 */
const SLOT = /\{(\w+)\}(을\(를\)|이\(가\)|은\(는\)|과\(와\)|\(으\)로)?/g;

/** The particle's two forms: after a final consonant, and after none. */
const FORMS: Record<string, [string, string]> = {
  "을(를)": ["을", "를"],
  "이(가)": ["이", "가"],
  "은(는)": ["은", "는"],
  "과(와)": ["과", "와"],
  "(으)로": ["으로", "로"],
};

/**
 * Which form of a particle follows `word`, by how its last letter is
 * read aloud: a Hangul syllable by its final consonant, a digit and a
 * Latin letter by their Korean reading ("R2" ends in 이, "app" in ㅂ).
 * `(으)로` takes 로 after ㄹ as after a vowel.
 */
export function josa(word: string, particle: string): string {
  const [closed, open] = FORMS[particle] ?? [particle, particle];
  const final = finalOf(word.trim().slice(-1));
  if (final === "none") return open;
  if (final === "rieul" && particle === "(으)로") return open;
  return closed;
}

function finalOf(letter: string): "none" | "rieul" | "other" {
  const code = letter.charCodeAt(0);
  if (code >= 0xac00 && code <= 0xd7a3) {
    const final = (code - 0xac00) % 28;
    return final === 0 ? "none" : final === 8 ? "rieul" : "other";
  }
  // 영 일 이 삼 사 오 육 칠 팔 구
  const digit = "0123456789".indexOf(letter);
  if (digit >= 0)
    return (
      [
        "other",
        "rieul",
        "none",
        "other",
        "none",
        "none",
        "other",
        "rieul",
        "rieul",
        "none",
      ] as const
    )[digit];
  const lower = letter.toLowerCase();
  if (lower === "l") return "rieul";
  if (lower !== "" && "mnkpt".includes(lower)) return "other";
  return "none";
}
