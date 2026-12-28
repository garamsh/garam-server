import { ImageOptimizerCache } from "next/dist/server/image-optimizer";
import { imageConfigDefault } from "next/dist/shared/lib/image-config";
import { shouldServeStreamingMetadata } from "next/dist/server/lib/streaming-metadata";
import { describe, expect, it } from "vitest";

import nextConfig from "../next.config";

// What the running server's `/_next/image` answers for an address,
// by Next's own check of the request against this configuration.
function refusal(url: string): string | undefined {
  const result = ImageOptimizerCache.validateParams(
    { headers: { accept: "image/webp" } } as never,
    { url, w: "640", q: "75" },
    { images: { ...imageConfigDefault, ...nextConfig.images } } as never,
    false,
  );
  return "errorMessage" in result ? result.errorMessage : undefined;
}

describe("the image optimizer", () => {
  it.each([
    "/landing/loa.webp",
    "/apple/Logo - SIWA - Left-aligned - White - Medium.svg",
  ])("takes the site's own picture %s", (url) => {
    expect(refusal(url)).toBeUndefined();
  });

  it.each([
    "/console/orgs/acme/cowork/0123/file",
    "/reads/files/photo.png",
    "/landing/photo.png?from=upload",
  ])("refuses %s", (url) => {
    expect(refusal(url)).toBe('"url" parameter is not allowed');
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
