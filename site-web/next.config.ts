import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

import type { NextConfig } from "next";

import { LANGUAGE_PAGES, languageAddress, LOCALES } from "./src/lib/locale";

/**
 * The paths of the browser API, read from the types the SDK ships:
 * a type is gone when the server runs, and the log of a request that
 * could not be proxied names its route (src/lib/proxy-log.ts).
 */
function apiPaths(): string[] {
  const types = readFileSync(
    path.join(__dirname, "node_modules/@garam/platform-sdk-ts/src/api.ts"),
    "utf8",
  );
  const paths = [...types.matchAll(/^ {4}"(\/[^"]*)": \{$/gm)].map(
    ([, found]) => found,
  );
  if (paths.length === 0) throw new Error("no path in the SDK's types");
  return paths;
}

/** The pages of one browser's sign-in (garam ADR-0462). */
const OWN_PAGES = ["/register/finish", "/sign-in-methods"];

/**
 * The route of every page under `src/app`, which `sitemap.xml` lists
 * (src/app/sitemap.ts), but the pages about a sign-in of the browser's own,
 * which have nothing to show anybody else. Any other new page is listed
 * without anyone adding it. A dynamic segment or a slot
 * has no one address to list, and stops the build until it is decided.
 */
function publicPages(): string[] {
  const app = path.join(__dirname, "src/app");
  return readdirSync(app, { recursive: true, encoding: "utf8" })
    .filter((file) => path.basename(file) === "page.tsx")
    .map((file) => {
      const segments = path.dirname(file).split(path.sep);
      if (segments.some((segment) => /^[[@]/.test(segment))) {
        throw new Error(`no sitemap address for ${file}`);
      }
      // A route group, and the root itself, add nothing to the address.
      return `/${segments.filter((s) => s !== "." && !s.startsWith("(")).join("/")}`;
    })
    .filter((page) => !OWN_PAGES.includes(page))
    .sort();
}

const nextConfig: NextConfig = {
  reactCompiler: true,
  // Metadata is not streamed, to any browser: a page read again with
  // its metadata still on the way is left without a <title> until it
  // arrives.
  htmlLimitedBots: /.*/,
  // `/en`, `/ko` and the same below them are answered by the page
  // without the prefix, in the language `src/proxy.ts` read off the
  // address (ADR-0443). The rewrite is here and not in the proxy: with
  // one the proxy made, the built server answered in the browser's
  // language.
  // The files the proxy does not run on, an address of none among them,
  // whose 404 is a page (ADR-0446).
  headers: async () =>
    ["/apple/:path*", "/landing/:path*"].map((source) => ({
      source,
      headers: [
        { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
        { key: "X-Content-Type-Options", value: "nosniff" },
      ],
    })),
  rewrites: async () =>
    LANGUAGE_PAGES.flatMap((page) =>
      LOCALES.map((locale) => ({
        source: languageAddress(page, locale),
        destination: page,
      })),
    ),
  // lib/design/ and lib/platform-sdk-ts/ ship TypeScript source, which
  // this app compiles.
  transpilePackages: ["@garam/design", "@garam/platform-sdk-ts"],
  // Emit a self-contained server so the container image carries only
  // the runtime it needs (deploy/local/Dockerfile.web).
  output: "standalone",
  env: {
    API_PATHS: JSON.stringify(apiPaths()),
    PUBLIC_PAGES: JSON.stringify(publicPages()),
  },
  // The optimizer resizes only the pictures the site ships with; any
  // other address of this origin is refused.
  images: {
    // Below the size of the volume the chart mounts for it
    // (deploy/charts/garam/templates/site.yaml).
    maximumDiskCacheSize: 32_000_000,
    localPatterns: [
      { pathname: "/landing/**", search: "" },
      { pathname: "/apple/**", search: "" },
    ],
  },
  // Dependencies are installed once for the workspace, in the root's
  // node_modules, so tracing starts there and the server sits at
  // .next/standalone/site-web/server.js.
  outputFileTracingRoot: path.join(__dirname, ".."),
  // @vercel/nft resolves package exports under `require`, which takes
  // @swc/helpers' cjs/ half; Node 22.12+ enables require(esm), so the
  // standalone server resolves the same specifiers to esm/ and that
  // half has to be traced as well.
  outputFileTracingIncludes: {
    "/*": [
      "../node_modules/.pnpm/@swc+helpers@*/node_modules/@swc/helpers/esm/**/*",
    ],
  },
};

export default nextConfig;
