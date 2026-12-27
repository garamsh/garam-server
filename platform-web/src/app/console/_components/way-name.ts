import type { SignInKind } from "@/features/auth";
import type { MessageKey } from "@/lib/messages";

const NAMES: Record<SignInKind, MessageKey> = {
  google: "shell.ways.google",
  apple: "shell.ways.apple",
  email: "shell.ways.email",
  username: "shell.ways.username",
};

/**
 * What a way to sign in is called, or null for a kind this release does
 * not know, which is named in general terms (garam ADR-0462 decision 18).
 */
export function wayName(kind: SignInKind): MessageKey | null {
  return Object.hasOwn(NAMES, kind) ? NAMES[kind] : null;
}
