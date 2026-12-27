import Image from "next/image";

import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";

import { AGE_CONFIRMED } from "../age-confirmed";
import { AUTH_WORDS } from "../words";

/** Approved label, the button's text and its accessible name. */
export const GOOGLE_SIGN_IN_LABEL = AUTH_WORDS.en.google;

/**
 * A Sign in with Google button as the branding guidelines lay out a
 * custom one (developers.google.com/identity/branding-guidelines):
 * Google's own "G" file beside the approved title, in the colours of the
 * design package's `google` tokens. It is the form's full width and 40px
 * high, as tall as Apple's, so the ways in stack as one column; large
 * text that wraps makes it taller.
 *
 * A form posted straight to the backend rather than a fetch: it answers
 * with a 302 to Google and sets the PKCE cookies on this origin.
 * `next` — where the sign-in lands, the issuer's authorization request
 * or a console path — travels in the body, so it reaches no URL; the
 * backend holds it with the login's state and lands there once signed
 * in. `ageConfirmed` says the person confirmed the age an account takes,
 * without which a first sign-in makes none and comes back to ask.
 */
export function GoogleSignInButton({
  next = null,
  ageConfirmed = false,
  intent = "signIn",
  locale,
}: {
  next?: string | null;
  ageConfirmed?: boolean;
  intent?: "signIn" | "continue";
  locale: Locale;
}) {
  return (
    <form method="post" action="/api/v1/auth/login/google" className="w-full">
      {next !== null && (
        <input type="hidden" name={RETURN_PARAM} value={next} />
      )}
      {ageConfirmed && (
        <input type="hidden" name={AGE_CONFIRMED} value="true" />
      )}
      <button
        type="submit"
        className="flex min-h-10 w-full cursor-pointer items-center justify-center gap-2.5 rounded-lg border border-google-border bg-google px-3 py-1.5 text-center text-base font-medium text-google-foreground transition-colors hover:bg-google-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring pointer-coarse:min-h-11"
      >
        <Image
          src="/google/g.svg"
          alt=""
          width={18}
          height={18}
          unoptimized
          priority
          className="shrink-0"
        />
        {
          AUTH_WORDS[locale][
            intent === "continue" ? "googleContinue" : "google"
          ]
        }
      </button>
    </form>
  );
}
