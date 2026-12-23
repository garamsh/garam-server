import { ImageOptimizerCache } from "next/dist/server/image-optimizer";
import { imageConfigDefault } from "next/dist/shared/lib/image-config";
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
    "/landing/desktop-chat-en.webp",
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
