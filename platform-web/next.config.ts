import { readFileSync, realpathSync } from "node:fs";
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
  // Metadata is not streamed, to any browser: a page read again with
  // its metadata still on the way is left without a <title> until it
  // arrives.
  htmlLimitedBots: /.*/,
  // lib/design/ and lib/platform-sdk-ts/ ship TypeScript source, which
  // this app compiles.
  transpilePackages: ["@garam/design", "@garam/platform-sdk-ts"],
  // Emit a self-contained server so the container image carries only
  // the runtime it needs (deploy/local/Dockerfile.web).
  output: "standalone",
  env: {
    EXCALIDRAW_PACKAGE: excalidraw,
    API_PATHS: JSON.stringify(apiPaths()),
  },
  // The console draws no picture through `next/image`, so the
  // optimizer's address is closed, and it keeps no cache on disk:
  // without the zero the server still makes the folder as it starts,
  // which the image's account may not.
  images: { unoptimized: true, maximumDiskCacheSize: 0 },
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
  // Every screen of the console is behind a sign-in, or is a published
  // page that is not offered to search engines (ADR-0299), so no answer
  // of this origin is indexed. It has no `robots.txt`: a crawler that
  // may not fetch a page never reads this header.
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [{ key: "X-Robots-Tag", value: "noindex" }],
      },
      // The files the proxy does not run on, an address of none among
      // them, whose 404 is a page (ADR-0446).
      ...["/excalidraw/:path*", "/pdfjs/:path*"].map((source) => ({
        source,
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Content-Type-Options", value: "nosniff" },
        ],
      })),
    ];
  },
  // The pages that draw the addresses of the menu's upper group
  // (ADR-0399). They are rewritten here and not in `proxy.ts`: a
  // proxy's rewrite is an absolute URL on the server's own host name,
  // which differs from the public one, so the server takes it for
  // another host, asks itself over HTTP and is redirected back.
  // `/console/chat` with no organization is its own page.
  async rewrites() {
    return {
      beforeFiles: [
        {
          source: "/console/chat",
          has: [
            {
              type: "query" as const,
              key: "org",
              value: "(?<org>[A-Za-z0-9_-]+)",
            },
          ],
          destination: "/console/orgs/:org/chat",
        },
        { source: "/console/documents", destination: "/console/shared" },
        {
          source: "/console/documents/:share",
          destination: "/console/shared/:share",
        },
        {
          source: "/console/documents/:share/export",
          destination: "/console/shared/:share/export",
        },
      ],
      afterFiles: [],
      fallback: [],
    };
  },
  // Old URLs a bookmark, a mail or a notice may hold. People and Agents
  // were one Members list until ADR-0116, and Operators and Hosts one
  // Places list from ADR-0204, then Places became Clusters, and
  // Clusters, Apps and Connections became Connectors (ADR-0387); a query
  // such as `?connect` carries over. `/members` alone is Admin's list of
  // members (ADR-0271), so only a person's page below it is redirected,
  // and `/members/add` is the form that adds one.
  // The connector program's own pages, and its instances', are gone: a
  // cluster is wholly its row on the connectors screen.
  async redirects() {
    return [
      ["/console/orgs/:org/members/:path((?!add$)[^/]+)+", "people/:path*"],
      // A list is a group of the connectors screen; a page below it
      // keeps its place under that group.
      ...[
        "clusters",
        "operators",
        "hosts",
        "places",
        "connectors/clusters",
      ].map((list) => [
        `/console/orgs/:org/${list}`,
        "connectors#bot-clusters",
      ]),
      ...["clusters", "operators", "places"].map((list) => [
        `/console/orgs/:org/${list}/:path+`,
        "connectors/clusters/:path*",
      ]),
      ["/console/orgs/:org/apps", "connectors#services"],
      ["/console/orgs/:org/apps/:path+", "connectors/services/:path*"],
      ["/console/orgs/:org/connectors/services", "connectors#services"],
      [
        "/console/orgs/:org/connectors/services/garam-bot-connector/:path*",
        "connectors#bot-clusters",
      ],
      ["/console/orgs/:org/connections", "connectors"],
      // Admin's overview is gone; the settings took its menu (ADR-0423).
      ["/console/orgs/:org/overview", "products"],
      // The list of projects is a tab of the members screen; a project
      // keeps its own page.
      ["/console/orgs/:org/projects", "members?tab=projects"],
    ]
      .map(([source, destination]) => ({
        source,
        destination: `/console/orgs/:org/${destination}`,
        permanent: false,
      }))
      .concat(
        {
          source: "/console/sessions",
          destination: "/console/account",
          permanent: false,
        },
        // The Inbox is done in the app (garam ADR-0475 decision 23).
        ...["/console/inbox", "/console/orgs/:org/mail"].map((source) => ({
          source,
          destination: "/console/in-app",
          permanent: false,
        })),
      );
  },
};

export default nextConfig;
