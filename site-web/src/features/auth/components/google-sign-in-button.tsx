import Image from "next/image";

import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

/** Approved label, carried by the button image and its accessible name. */
export const GOOGLE_SIGN_IN_LABEL = "Sign in with Google";

/**
 * Google's own sign-in button asset, unmodified
 * (developers.google.com/identity/branding-guidelines): the mark,
 * colors, font, and spacing are baked into the image, and the light and
 * dark variants swap with the theme.
 *
 * A form posted straight to the backend rather than a fetch: it answers
 * with a 302 to Google and sets the PKCE cookies on this origin.
 * `next` — where the sign-in lands, the issuer's authorization request
 * or a console path — travels in the body, so it reaches no URL; the
 * backend holds it with the login's state and lands there once signed
 * in.
 */
export function GoogleSignInButton({ next = null }: { next?: string | null }) {
  return (
    <form method="post" action="/api/v1/auth/login/google">
      {next !== null && (
        <input type="hidden" name={RETURN_PARAM} value={next} />
      )}
      <button
        type="submit"
        aria-label={GOOGLE_SIGN_IN_LABEL}
        className="inline-block cursor-pointer rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <Image
          src="/google/sign-in-with-google-light.png"
          alt=""
          width={180}
          height={40}
          priority
          className="dark:hidden"
        />
        <Image
          src="/google/sign-in-with-google-dark.png"
          alt=""
          width={180}
          height={40}
          priority
          className="hidden dark:block"
        />
      </button>
    </form>
  );
}
