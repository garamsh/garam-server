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
  // Where the console is served (ADR-0131). A signed-in visitor, and
  // every address under `/console`, is sent there. It is read when a
  // request arrives rather than when the image is built, so one image
  // serves every deployment.
  GARAM_CONSOLE_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://console.garam.localhost:3000"),
  // Where cowork's web app is served (ADR-0135), the other app the site
  // hands a sign-in to. Read when a request arrives, as the console's.
  GARAM_COWORK_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://cowork.garam.localhost:3100"),
  // Where the release storage is served: `index.json`, each release's
  // package files and `signing-key.asc` sit under it. Unset, the
  // download page says no release is published yet.
  GARAM_RELEASES_URL: z.url().optional(),
  // The package signing key's fingerprint, 40 hex digits, spaces
  // allowed. Unset, the page links the issue that publishes it rather
  // than showing a value.
  GARAM_SIGNING_KEY_FINGERPRINT: z
    .string()
    .regex(/^([0-9A-Fa-f]{4} ?){10}$|^[0-9A-Fa-f]{40}$/u)
    .optional(),
});

/**
 * The validated environment. A missing value fails at import rather
 * than inside the first request that needs it.
 */
export const env = schema.parse({
  GARAM_API_URL: process.env.GARAM_API_URL,
  GARAM_CONSOLE_URL: process.env.GARAM_CONSOLE_URL,
  GARAM_COWORK_URL: process.env.GARAM_COWORK_URL,
  GARAM_RELEASES_URL: process.env.GARAM_RELEASES_URL || undefined,
  GARAM_SIGNING_KEY_FINGERPRINT:
    process.env.GARAM_SIGNING_KEY_FINGERPRINT || undefined,
});
