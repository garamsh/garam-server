import { shouldServeStreamingMetadata } from "next/dist/server/lib/streaming-metadata";
import { describe, expect, it } from "vitest";

import nextConfig from "../next.config";

describe("the image optimizer", () => {
  // Next answers 404 at `/_next/image` for every address when the
  // pictures are unoptimized, an uploaded file's included.
  it("is closed", () => {
    expect(nextConfig.images?.unoptimized).toBe(true);
  });
});

describe("search", () => {
  it("asks no search engine to index anything the console answers", async () => {
    await expect(nextConfig.headers!()).resolves.toContainEqual({
      source: "/:path*",
      headers: [{ key: "X-Robots-Tag", value: "noindex" }],
    });
  });
});

describe("the metadata", () => {
  const BROWSER =
    "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36";

  // By Next's own reading of the request. Left to its default, the
  // same browser is sent the page ahead of its <title>.
  it("arrives with the page in a browser", () => {
    expect(shouldServeStreamingMetadata(BROWSER, undefined)).toBe(true);
    expect(
      shouldServeStreamingMetadata(BROWSER, nextConfig.htmlLimitedBots?.source),
    ).toBe(false);
  });
});
