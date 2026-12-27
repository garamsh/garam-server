import { createHash } from "node:crypto";

import { THEME_SCRIPT } from "@garam/design/lib/theme";

import { EMBED_FRAMES } from "@/lib/embeds";
import { PUBLISHED_STYLE } from "@/lib/published-style";

/** A source naming one inline script or style by what it says. */
const hashOf = (text: string) =>
  `'sha256-${createHash("sha256").update(text).digest("base64")}'`;

const THEME = hashOf(THEME_SCRIPT);
const PUBLISHED = hashOf(PUBLISHED_STYLE);

const written = (directives: Record<string, (string | false)[]>) =>
  Object.entries(directives)
    .map(([name, sources]) => [name, ...sources.filter(Boolean)].join(" "))
    .join("; ");

/**
 * What a published page may do: show its words, their style and the
 * pictures its writer linked. It runs no script at all (ADR-0446).
 */
const published = written({
  "default-src": ["'none'"],
  "style-src": [PUBLISHED],
  // A writer may link a picture from anywhere.
  "img-src": ["'self'", "https:"],
  "base-uri": ["'none'"],
  "form-action": ["'none'"],
  "frame-ancestors": ["'none'"],
});

export interface Deployment {
  // The site's address, where signing out and signing in are sent.
  siteUrl: string;
  // The host previews are served below, where there is one.
  previewHost?: string;
  // Next's development server builds with `eval`.
  development: boolean;
}

/** What a screen of the console may load, run and be sent to. */
function console_(nonce: string, deployment: Deployment) {
  const { siteUrl, previewHost, development } = deployment;
  return written({
    "default-src": ["'self'"],
    "script-src": [
      "'self'",
      `'nonce-${nonce}'`,
      THEME,
      development && "'unsafe-eval'",
    ],
    // The editors, the canvas and the screen view style what they draw.
    "style-src": ["'self'", "'unsafe-inline'"],
    // A page printed to PDF shows the pictures its writer linked from
    // anywhere; `data:` and `blob:` are the canvas's and the screen
    // view's own.
    "img-src": ["'self'", "data:", "blob:", "https:"],
    "font-src": ["'self'"],
    // A bot's screen is read from its preview host (garam ADR-0343).
    "connect-src": [
      "'self'",
      !!previewHost && `https://*.preview.${previewHost}`,
      !!previewHost && `wss://*.preview.${previewHost}`,
    ],
    "media-src": ["'self'"],
    "worker-src": ["'self'"],
    "frame-src": EMBED_FRAMES,
    "object-src": ["'none'"],
    "base-uri": ["'none'"],
    "frame-ancestors": ["'none'"],
    // A form posted before the page's script runs is redirected there.
    "form-action": ["'self'", new URL(siteUrl).origin],
  });
}

export const contentSecurityPolicy = (
  pathname: string,
  nonce: string,
  deployment: Deployment,
) => (pathname.startsWith("/p/") ? published : console_(nonce, deployment));

// An address that carries a token or a code is told to no other page.
const SECRET_ADDRESS =
  /^\/(p|console\/invitations|auth)\/|^(\/console)?\/device$/;

/** The headers an answer of this origin carries beside its policy. */
export const securityHeaders = (pathname: string) => ({
  "X-Content-Type-Options": "nosniff",
  "Referrer-Policy": SECRET_ADDRESS.test(pathname)
    ? "no-referrer"
    : "strict-origin-when-cross-origin",
  "Permissions-Policy": [
    "accelerometer",
    "bluetooth",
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
