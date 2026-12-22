/** A script whose one character stands for a name by itself. */
const WIDE =
  /\p{Script=Hangul}|\p{Script=Han}|\p{Script=Hiragana}|\p{Script=Katakana}/u;

/**
 * The letters a person's or a team's mark shows: one character of a
 * name in Hangul or another wide script, which two would not fit, else
 * the initials of its first two words, or a one-word name's first two.
 */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  const first = Array.from(words[0] ?? "");
  if (WIDE.test(first[0] ?? "")) return first[0];
  const letters =
    words.length < 2 ? first.slice(0, 2) : [first[0], Array.from(words[1])[0]];
  return letters.join("").toUpperCase();
}
