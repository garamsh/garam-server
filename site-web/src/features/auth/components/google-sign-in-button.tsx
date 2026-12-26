import { Roboto } from "next/font/google";

import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";

import { AGE_CONFIRMED } from "../age-confirmed";
import { AUTH_WORDS } from "../words";

/** The title's face, which the guidelines set as Roboto Medium; Korean
 *  falls back to the page's face, Roboto having no Hangul. */
const roboto = Roboto({ weight: "500", subsets: ["latin"] });

/** Approved label, the button's text and its accessible name. */
export const GOOGLE_SIGN_IN_LABEL = AUTH_WORDS.en.google;

/**
 * Google's "G" in its four standard colours, drawn as the branding
 * guidelines' logo file draws it, at the 18px those guidelines set
 * beside a 14px title.
 */
function GoogleMark() {
  return (
    <svg viewBox="0 0 48 48" aria-hidden className="size-[18px] shrink-0">
      <path
        fill="#EA4335"
        d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
      />
      <path
        fill="#4285F4"
        d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
      />
      <path
        fill="#FBBC05"
        d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
      />
      <path
        fill="#34A853"
        d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
      />
    </svg>
  );
}

/**
 * A Sign in with Google button as the branding guidelines lay out a
 * custom one (developers.google.com/identity/branding-guidelines): the
 * standard-colour "G" on a white button with a #747775 border on the
 * light theme, on #131314 with a #8E918F border on the dark one, and
 * the approved title in Roboto Medium, in the visitor's language. It is the form's full
 * width and 40px high, as tall as Apple's and the password button, so
 * the ways in stack as one column; large text that wraps makes it taller.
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
  locale,
}: {
  next?: string | null;
  ageConfirmed?: boolean;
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
        style={{ fontFamily: `${roboto.style.fontFamily}, var(--font-sans)` }}
        className="flex min-h-10 w-full cursor-pointer items-center justify-center gap-2.5 rounded-lg border border-[#747775] bg-white px-3 py-1.5 text-center text-sm font-medium text-[#1F1F1F] transition-colors hover:bg-[#F7F8F8] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring pointer-coarse:min-h-11 dark:border-[#8E918F] dark:bg-[#131314] dark:text-[#E3E3E3] dark:hover:bg-[#1C1C1D]"
      >
        <GoogleMark />
        {AUTH_WORDS[locale].google}
      </button>
    </form>
  );
}
