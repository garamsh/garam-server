import { createHash } from "node:crypto";

import { THEME_SCRIPT } from "@garam/design/lib/theme";

const THEME = `'sha256-${createHash("sha256").update(THEME_SCRIPT).digest("base64")}'`;

export interface Deployment {
  // The console's address, where a sign-in is handed on.
  consoleUrl: string;
  // Next's development server builds with `eval`.
  development: boolean;
}

const written = (directives: Record<string, (string | false)[]>) =>
  Object.entries(directives)
    .map(([name, sources]) => [name, ...sources.filter(Boolean)].join(" "))
    .join("; ");

/** What a page of the site may load, run and be sent to (ADR-0446). */
export function contentSecurityPolicy(
  nonce: string,
  { consoleUrl, development }: Deployment,
) {
  return written({
    "default-src": ["'self'"],
    "script-src": [
      "'self'",
      `'nonce-${nonce}'`,
      THEME,
      development && "'unsafe-eval'",
    ],
    // The shared components style themselves as they draw.
    "style-src": ["'self'", "'unsafe-inline'"],
    "img-src": ["'self'", "data:"],
    "font-src": ["'self'"],
    "connect-src": ["'self'"],
    "frame-src": ["'none'"],
    "object-src": ["'none'"],
    "base-uri": ["'none'"],
    "frame-ancestors": ["'none'"],
    // The sign-in buttons post here, and the server sends the browser on
    // to the provider.
    "form-action": [
      "'self'",
      "https://accounts.google.com",
      "https://appleid.apple.com",
      new URL(consoleUrl).origin,
      // The desktop app's sign-in ends on its own loopback port, and a
      // form's redirects are held to this to their end (ADR-0446).
      "http://127.0.0.1:*",
      // The phone app's ends on the scheme it owns, which the
      // confirmation page's form is redirected to (ADR-0451).
      "sh.garam.mobile:",
    ],
  });
}

// An address that carries a code or a confirmation is told to no other
// page.
const SECRET_ADDRESS = /^\/(device|oauth\/confirm)$/;

/** The headers an answer of this origin carries beside its policy. */
export const securityHeaders = (pathname: string) => ({
  "X-Content-Type-Options": "nosniff",
  "Referrer-Policy": SECRET_ADDRESS.test(pathname)
    ? "no-referrer"
    : "strict-origin-when-cross-origin",
  "Permissions-Policy": [
    "accelerometer",
    "camera",
    "display-capture",
    "geolocation",
    "gyroscope",
    "hid",
    "magnetometer",
    "microphone",
    "midi",
    "payment",
    "serial",
    "usb",
  ]
    .map((feature) => `${feature}=()`)
    .join(", "),
  // The app says it: the chart renders no gateway that could.
  "Strict-Transport-Security": "max-age=31536000",
});
