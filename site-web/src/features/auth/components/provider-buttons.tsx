import type { Locale } from "@/lib/locale";

import { AppleSignInButton } from "./apple-sign-in-button";
import { GoogleSignInButton } from "./google-sign-in-button";

/**
 * A button for each provider garam registered, Apple's first, as
 * discussion 9 decided. Nothing where it registered neither.
 */
export function ProviderButtons({
  providers,
  next,
  ageConfirmed = false,
  intent = "signIn",
  locale,
}: {
  providers: readonly string[];
  next: string;
  ageConfirmed?: boolean;
  /** Whether the buttons sign in or make an account, which words them. */
  intent?: "signIn" | "continue";
  locale: Locale;
}) {
  const button = { next, ageConfirmed, intent, locale };
  return (
    <div className="flex flex-col gap-3">
      {providers.includes("apple") && <AppleSignInButton {...button} />}
      {providers.includes("google") && <GoogleSignInButton {...button} />}
    </div>
  );
}

/** Whether garam registered a provider a button can be drawn for. */
export function offersProvider(providers: readonly string[]): boolean {
  return providers.includes("apple") || providers.includes("google");
}
