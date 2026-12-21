import { describe, expect, it, vi } from "vitest";

const asked = vi.hoisted(() => ({ connection: false }));
vi.mock("next/server", () => ({
  connection: async () => {
    asked.connection = true;
  },
}));
vi.mock("@/features/releases", () => ({
  listReleases: async () => {
    // The list is read only once the page has waited for a request.
    expect(asked.connection).toBe(true);
    return { state: "unavailable" };
  },
  ReleaseList: () => null,
  SigningKey: () => null,
  signingKeyUrlOf: () => "",
}));

describe("the download page", () => {
  it("reads the release list at request time, so a build never bakes it", async () => {
    const page = await import("../page");

    await page.default();

    expect(asked.connection).toBe(true);
    // A revalidate window would have Next prerender the page at build.
    expect("revalidate" in page).toBe(false);
  });
});
