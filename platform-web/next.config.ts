import { realpathSync } from "node:fs";
import path from "node:path";

import type { NextConfig } from "next";

// Where the Excalidraw package sits under the workspace's root, which
// is where the standalone server keeps it too: pnpm links it into this
// app's node_modules, and the standalone output keeps the files traced
// at their real place and not the link (app/excalidraw/fonts).
const excalidraw = path.relative(
  path.join(__dirname, ".."),
  realpathSync(path.join(__dirname, "node_modules/@excalidraw/excalidraw")),
);

const nextConfig: NextConfig = {
  reactCompiler: true,
  // lib/design/ and lib/platform-sdk-ts/ ship TypeScript source, which
  // this app compiles.
  transpilePackages: ["@garam/design", "@garam/platform-sdk-ts"],
  // Emit a self-contained server so the container image carries only
  // the runtime it needs (deploy/local/Dockerfile.web).
  output: "standalone",
  env: { EXCALIDRAW_PACKAGE: excalidraw },
  // Dependencies are installed once for the workspace, in the root's
  // node_modules, so tracing starts there and the server sits at
  // .next/standalone/platform-web/server.js.
  outputFileTracingRoot: path.join(__dirname, ".."),
  // @vercel/nft resolves package exports under `require`, which takes
  // @swc/helpers' cjs/ half; Node 22.12+ enables require(esm), so the
  // standalone server resolves the same specifiers to esm/ and that
  // half has to be traced as well.
  outputFileTracingIncludes: {
    "/*": [
      "../node_modules/.pnpm/@swc+helpers@*/node_modules/@swc/helpers/esm/**/*",
    ],
    // The canvas editor's fonts, which app/excalidraw/fonts reads from
    // the package at run time (ADR-0285).
    "/excalidraw/fonts/[...file]": [
      "./node_modules/@excalidraw/excalidraw/dist/prod/fonts/**/*",
    ],
  },
  // Old URLs a bookmark may hold. People and Agents were one Members
  // list until ADR-0116, and Operators and Hosts one Places list from
  // ADR-0204, then Places became Clusters; a query such as `?connect`
  // carries over. `/members` alone is Admin's list of members (ADR-0271),
  // so only a person's page below it is redirected.
  async redirects() {
    return [
      ["/console/orgs/:org/members/:path+", "people/:path*"],
      ["/console/orgs/:org/operators/:path*", "clusters/:path*"],
      ["/console/orgs/:org/hosts", "clusters"],
      ["/console/orgs/:org/places/:path*", "clusters/:path*"],
      ["/console/orgs/:org/places", "clusters"],
    ].map(([source, destination]) => ({
      source,
      destination: `/console/orgs/:org/${destination}`,
      permanent: false,
    }));
  },
};

export default nextConfig;
