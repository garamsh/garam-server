import Image from "next/image";

import { APP_PARAM, type HandoffApp } from "@garam/platform-sdk-ts/handoff";
import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

/** Apple's approved title, the button's text and its accessible name. */
export const APPLE_SIGN_IN_LABEL = "Sign in with Apple";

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
 * the dark one. It is 40px high like Google's, so the two stack evenly.
 *
 * A form posted straight to the backend, as Google's is: it answers
 * with a 302 to Apple and sets the PKCE cookies on this origin, and
 * Apple posts its answer back to the backend's callback (ADR-0235).
 * `returnPath` and the `app` it is a path on travel in the body, so
 * they reach no URL.
 */
export function AppleSignInButton({
  app = "console",
  returnPath = null,
}: {
  app?: HandoffApp;
  returnPath?: string | null;
}) {
  return (
    <form method="post" action="/api/v1/auth/login/apple">
      <input type="hidden" name={APP_PARAM} value={app} />
      {returnPath !== null && (
        <input type="hidden" name={RETURN_PARAM} value={returnPath} />
      )}
      <button
        type="submit"
        className="flex h-10 min-w-45 cursor-pointer items-center overflow-hidden rounded-full bg-black pr-5 font-system text-base leading-none font-medium text-white focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring dark:bg-white dark:text-black"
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
        {APPLE_SIGN_IN_LABEL}
      </button>
    </form>
  );
}
