import Image from "next/image";

import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

import type { Locale } from "@/lib/locale";

import { AGE_CONFIRMED } from "../age-confirmed";
import { AUTH_WORDS } from "../words";

/** Apple's approved title, the button's text and its accessible name. */
export const APPLE_SIGN_IN_LABEL = AUTH_WORDS.en.apple;

/**
 * Apple's left-aligned logo file, unmodified, from Apple Design
 * Resources (`public/apple/README.md`): the black mark on the white
 * rectangle of the white button, which is the one drawn on either theme.
 */
const LOGO = encodeURI(
  "/apple/Logo - SIWA - Left-aligned - Black - Medium.svg",
);

/** The Medium logo file's own size; it is drawn at the button's height. */
const LOGO_WIDTH = 31;
const LOGO_HEIGHT = 44;

/**
 * A custom Sign in with Apple button as Apple's guidelines lay one out
 * (developer.apple.com/design/human-interface-guidelines/sign-in-with-apple):
 * Apple's own logo file at the button's full height, the approved title
 * beside it, in the colours of the design package's `apple` tokens: white
 * with black on either theme. It is the form's full width and 40px high like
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
  intent = "signIn",
  locale,
}: {
  next?: string | null;
  ageConfirmed?: boolean;
  intent?: "signIn" | "continue";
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
        className="flex h-10 w-full cursor-pointer items-center justify-center overflow-hidden rounded-lg border border-apple-border bg-apple pr-1.5 text-base leading-none font-medium text-apple-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring pointer-coarse:h-11"
      >
        <Image
          src={LOGO}
          alt=""
          width={LOGO_WIDTH}
          height={LOGO_HEIGHT}
          unoptimized
          priority
          className="h-[38px] w-auto"
        />
        {AUTH_WORDS[locale][intent === "continue" ? "appleContinue" : "apple"]}
      </button>
    </form>
  );
}
