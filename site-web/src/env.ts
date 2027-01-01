import { z } from "zod";

// The single typed entry point for environment variables. Every other
// module imports `env` from here rather than reading `process.env`.
const schema = z.object({
  // Base URL of the Go backend; browsers never see it. Production has
  // no default, so a missing value fails fast instead of silently
  // calling localhost.
  GARAM_API_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://localhost:8080"),
  // Where this site is served: what a page's canonical address, the
  // share picture, `robots.txt` and `sitemap.xml` are written under.
  GARAM_SITE_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://garam.localhost:3001"),
  // Where the console is served (ADR-0131). A signed-in visitor, and
  // every address under `/console`, is sent there. It is read when a
  // request arrives rather than when the image is built, so one image
  // serves every deployment.
  GARAM_CONSOLE_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://console.garam.localhost:3000"),
  // Where the release storage is served: `index.json`, each release's
  // package files and `signing-key.asc` sit under it. Unset, the
  // download page says it cannot read the release list.
  GARAM_RELEASES_URL: z.url().optional(),
  // The package signing key's fingerprint, 40 hex digits, spaces
  // allowed. Unset, the page links the issue that publishes it rather
  // than showing a value.
  GARAM_SIGNING_KEY_FINGERPRINT: z
    .string()
    .regex(/^([0-9A-Fa-f]{4} ?){10}$|^[0-9A-Fa-f]{40}$/u)
    .optional(),
  // Whether `/help` and `/help/ko` are served. The console reads the
  // same variable and links the page only then.
  GARAM_HELP_PAGE: z.stringbool().default(false),
  // Who signs garam's phone app, which the association files name
  // (ADR-0452): the Apple developer team, and the SHA-256 fingerprints
  // of the Android certificates, comma-separated. Unset, the file is
  // not served.
  GARAM_APPLE_TEAM_ID: z
    .string()
    .regex(/^([A-Z0-9]{10})?$/u)
    .optional(),
  GARAM_ANDROID_CERT_SHA256: z
    .string()
    .regex(
      /^$|^\s*([0-9A-Fa-f]{2}:){31}[0-9A-Fa-f]{2}(\s*,\s*([0-9A-Fa-f]{2}:){31}[0-9A-Fa-f]{2})*\s*$/u,
    )
    .optional(),
});

/**
 * The validated environment. A missing value fails at import rather
 * than inside the first request that needs it.
 */
export const env = schema.parse({
  GARAM_API_URL: process.env.GARAM_API_URL,
  GARAM_SITE_URL: process.env.GARAM_SITE_URL,
  GARAM_CONSOLE_URL: process.env.GARAM_CONSOLE_URL,
  GARAM_RELEASES_URL: process.env.GARAM_RELEASES_URL || undefined,
  GARAM_SIGNING_KEY_FINGERPRINT: process.env.GARAM_SIGNING_KEY_FINGERPRINT,
  GARAM_HELP_PAGE: process.env.GARAM_HELP_PAGE,
  GARAM_APPLE_TEAM_ID: process.env.GARAM_APPLE_TEAM_ID,
  GARAM_ANDROID_CERT_SHA256: process.env.GARAM_ANDROID_CERT_SHA256,
});
