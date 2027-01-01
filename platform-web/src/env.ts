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
  // Where the site is served (ADR-0131): the landing page and the way
  // in. A visitor without a session is sent there to sign in, and
  // returned here. It is read when a request arrives, so one image
  // serves every deployment.
  GARAM_SITE_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://garam.localhost:3001"),
  // This console's own origin, which its redirect URI as the issuer's
  // web client `console` is under (garam ADR-0340). The address a
  // request reached the process by is the ingress's, not the one the
  // deployment registered.
  GARAM_CONSOLE_URL:
    process.env.NODE_ENV === "production"
      ? z.url()
      : z.url().default("http://console.garam.localhost:3000"),
  // Whether a person may ask for their account to be deleted (garam
  // ADR-0420). The api reads the same variable and refuses the request
  // without it.
  GARAM_ACCOUNT_DELETION: z.stringbool().default(false),
  // Whether the site serves its help page, which the console's bar
  // links. The site reads the same variable.
  GARAM_HELP_PAGE: z.stringbool().default(false),
  // The host previews are served below (garam ADR-0343), which the api
  // reads under the same name; unset serves none.
  GARAM_PREVIEW_HOST: z.string().optional(),
});

/**
 * The validated environment. A missing value fails at import rather
 * than inside the first request that needs it.
 */
export const env = schema.parse({
  GARAM_API_URL: process.env.GARAM_API_URL,
  GARAM_SITE_URL: process.env.GARAM_SITE_URL,
  GARAM_CONSOLE_URL: process.env.GARAM_CONSOLE_URL,
  GARAM_ACCOUNT_DELETION: process.env.GARAM_ACCOUNT_DELETION,
  GARAM_HELP_PAGE: process.env.GARAM_HELP_PAGE,
  GARAM_PREVIEW_HOST: process.env.GARAM_PREVIEW_HOST || undefined,
});
