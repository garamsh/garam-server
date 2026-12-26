import { readFileSync } from "node:fs";
import path from "node:path";

import type { NextConfig } from "next";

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

const nextConfig: NextConfig = {
  reactCompiler: true,
  // lib/design/ and lib/platform-sdk-ts/ ship TypeScript source, which
  // this app compiles.
  transpilePackages: ["@garam/design", "@garam/platform-sdk-ts"],
  // Emit a self-contained server so the container image carries only
  // the runtime it needs (deploy/local/Dockerfile.web).
  output: "standalone",
  env: { API_PATHS: JSON.stringify(apiPaths()) },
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
