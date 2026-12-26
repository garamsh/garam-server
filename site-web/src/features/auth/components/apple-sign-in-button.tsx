import Image from "next/image";

import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";

import { AGE_CONFIRMED } from "../age-confirmed";
import { AUTH_WORDS } from "../words";

/** Apple's approved title, the button's text and its accessible name. */
export const APPLE_SIGN_IN_LABEL = AUTH_WORDS.en.apple;

/**
 * Apple's left-aligned logo files, unmodified, from Apple Design
 * Resources (`public/apple/README.md`). Each file is the Apple mark on
 * a rectangle of its button's background: "White" is the white mark
 * for the black button, "Black" the black mark for the white one.
 */
const LOGO_ON_BLACK = encodeURI(
  "/apple/Logo - SIWA - Left-aligned - White - Medium.svg",
);
const LOGO_ON_WHITE = encodeURI(
  "/apple/Logo - SIWA - Left-aligned - Black - Medium.svg",
);

/** The Medium logo file's own size; it is drawn at the button's height. */
const LOGO_WIDTH = 31;
const LOGO_HEIGHT = 44;

/**
 * A custom Sign in with Apple button as Apple's guidelines lay one out
 * (developer.apple.com/design/human-interface-guidelines/sign-in-with-apple):
 * Apple's own logo file at the button's full height, the approved title
 * in the system font beside it, black on the light theme and white on
 * the dark one. It is the form's full width and 40px high like
 * Google's, the logo and title centred together, so the two stack as
 * one column; the guidelines let a custom button set its width and
 * corner radius.
 *
 * A form posted straight to the backend, as Google's is: it answers
 * with a 302 to Apple and sets the PKCE cookies on this origin, and
 * Apple posts its answer back to the backend's callback (ADR-0235).
 * `next`, where the sign-in lands, travels in the body, so it reaches no
 * URL. `ageConfirmed` says the person confirmed the age an account takes,
 * without which a first sign-in makes none and comes back to ask.
 */
export function AppleSignInButton({
  next = null,
  ageConfirmed = false,
  locale,
}: {
  next?: string | null;
  ageConfirmed?: boolean;
  locale: Locale;
}) {
  return (
    <form method="post" action="/api/v1/auth/login/apple" className="w-full">
      {next !== null && (
        <input type="hidden" name={RETURN_PARAM} value={next} />
      )}
      {ageConfirmed && (
        <input type="hidden" name={AGE_CONFIRMED} value="true" />
      )}
      <button
        type="submit"
        className="flex h-10 w-full cursor-pointer items-center justify-center overflow-hidden rounded-lg bg-black pr-4 font-system text-base leading-none font-medium text-white focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring pointer-coarse:h-11 dark:bg-white dark:text-black"
      >
        <Image
          src={LOGO_ON_BLACK}
          alt=""
          width={LOGO_WIDTH}
          height={LOGO_HEIGHT}
          priority
          className="h-10 w-auto dark:hidden"
        />
        <Image
          src={LOGO_ON_WHITE}
          alt=""
          width={LOGO_WIDTH}
          height={LOGO_HEIGHT}
          priority
          className="hidden h-10 w-auto dark:block"
        />
        {AUTH_WORDS[locale].apple}
      </button>
    </form>
  );
}
