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
    await expect(nextConfig.headers!()).resolves.toEqual([
      {
        source: "/:path*",
        headers: [{ key: "X-Robots-Tag", value: "noindex" }],
      },
    ]);
  });
});
