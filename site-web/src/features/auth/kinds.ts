import type { components } from "@garam/platform-sdk-ts/api";

import type { Locale } from "@/lib/locale";

/** What a way to sign in is (garam ADR-0462). */
export type SignInKind = components["schemas"]["SignInKind"];

/** A kind that is proven at its provider. */
export type ProviderKind = "google" | "apple";

export function isProvider(kind: string): kind is ProviderKind {
  return kind === "google" || kind === "apple";
}

/** The ways the page offers, in the order it lists them. */
export const OFFERED = ["google", "apple", "email"] as const;

/** A kind the page of the ways can add. */
export type OfferedKind = (typeof OFFERED)[number];

export function isOffered(kind: unknown): kind is OfferedKind {
  return OFFERED.some((offered) => offered === kind);
}

/** A kind the page of the ways can take off. */
export function isKnown(kind: unknown): kind is SignInKind {
  return kind === "username" || isOffered(kind);
}

/** Each kind by its name, and as what somebody signs in with. */
const NAMES = {
  en: {
    google: ["Google", "Google"],
    apple: ["Apple", "Apple"],
    email: ["Email", "email"],
    username: ["Username", "a username"],
  },
  ko: {
    google: ["Google", "Google로"],
    apple: ["Apple", "Apple로"],
    email: ["이메일", "이메일로"],
    username: ["사용자 이름", "사용자 이름으로"],
  },
} satisfies Record<Locale, Record<SignInKind, [string, string]>>;

/** What a kind this release does not know is called. */
const OTHER = {
  en: ["Another way", "another way"],
  ko: ["다른 방법", "다른 방법으로"],
} satisfies Record<Locale, [string, string]>;

/** The name of `kind`, and a general one where it is not known. */
export function nameOf(kind: SignInKind, locale: Locale): string {
  return (isKnown(kind) ? NAMES[locale][kind] : OTHER[locale])[0];
}

/** `kinds` as what somebody signs in with, any one of them. */
export function withAny(kinds: readonly SignInKind[], locale: Locale): string {
  if (kinds.length === 0) return OTHER[locale][1];
  const last = kinds[kinds.length - 1];
  const words = [
    ...kinds.slice(0, -1).map((kind) => nameOf(kind, locale)),
    (isKnown(last) ? NAMES[locale][last] : OTHER[locale])[1],
  ];
  return new Set(words).size === 1
    ? words[0]
    : words.join(locale === "ko" ? ", " : " or ");
}
