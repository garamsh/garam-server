import { Refusal } from "@garam/design/components/refusal";

import type { Locale } from "@/lib/locale";

import { AUTH_WORDS } from "../words";

/** The words for each code garam's provider callback answers with. */
const OUTCOMES = {
  oauth_failed: "oauthFailed",
  account_erasing: "accountErasing",
  too_many_sign_ins: "tooManySignIns",
} as const;

/** What a provider's sign-in that did not finish is said as. */
export const LAPSED = "oauth_failed";

/**
 * Why a sign-in did not finish at its provider, as the page's `error`
 * parameter names it, and nothing for a value this page knows no words
 * for. A cancel is the person's own choice and reads as a note; the rest
 * are refusals.
 */
export function ProviderOutcome({
  code,
  locale,
}: {
  code: unknown;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  if (code === "oauth_cancelled") {
    return (
      <p role="status" className="text-muted-foreground">
        {words.oauthCancelled}
      </p>
    );
  }
  if (typeof code !== "string" || !Object.hasOwn(OUTCOMES, code)) return null;
  return <Refusal>{words[OUTCOMES[code as keyof typeof OUTCOMES]]}</Refusal>;
}
