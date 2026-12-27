import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { server } from "@/testing/setup";

const INDEX = "https://dl.example.test/index.json";

const file = {
  name: "garam_0.1.0_amd64.deb",
  product: "garam",
  kind: "deb",
  size: 1048576,
  sha256: "a".repeat(64),
  signature: "garam_0.1.0_amd64.deb.sig",
};
const index = {
  releases: [
    {
      version: "0.1.0",
      prerelease: false,
      date: "2026-12-12T00:00:00Z",
      files: [file],
    },
  ],
};

// The address is read once when `@/env` loads, so each case loads the
// module again under the address it names.
async function load(releasesUrl: string | undefined) {
  vi.resetModules();
  vi.stubEnv("GARAM_RELEASES_URL", releasesUrl ?? "");
  return (await import("../api/list-releases")).listReleases;
}

afterEach(() => {
  vi.unstubAllEnvs();
  vi.useRealTimers();
});

describe("listReleases", () => {
  it("is unavailable without a storage address", async () => {
    const list = await load(undefined);
    expect(await list()).toEqual({ state: "unavailable" });
  });

  it("reads index.json under the storage address", async () => {
    server.use(http.get(INDEX, () => HttpResponse.json(index)));
    const list = await load("https://dl.example.test/");
    const listing = await list();
    expect(listing).toMatchObject({
      state: "ready",
      baseUrl: "https://dl.example.test",
    });
  });

  // Each refusal reads beside the accepted index above, one edit away.
  it("refuses an index that is not the manifest shape", async () => {
    server.use(
      http.get(INDEX, () =>
        HttpResponse.json({ releases: [{ version: "x" }] }),
      ),
    );
    const list = await load("https://dl.example.test");
    expect(await list()).toEqual({ state: "unavailable" });
  });

  it("refuses a file name that climbs out of the release", async () => {
    const bad = structuredClone(index);
    bad.releases[0]!.files[0]!.name = "../evil.deb";
    server.use(http.get(INDEX, () => HttpResponse.json(bad)));
    const list = await load("https://dl.example.test");
    expect(await list()).toEqual({ state: "unavailable" });
  });

  it("is unavailable when the storage errors or cannot be reached", async () => {
    const list = await load("https://dl.example.test");
    server.use(http.get(INDEX, () => new HttpResponse(null, { status: 500 })));
    expect(await list()).toEqual({ state: "unavailable" });
    server.use(http.get(INDEX, () => HttpResponse.error()));
    expect(await list()).toEqual({ state: "unavailable" });
  });

  it("keeps a listing it read for a minute, and no failure", async () => {
    let reads = 0;
    let up = false;
    server.use(
      http.get(INDEX, () => {
        reads += 1;
        return up
          ? HttpResponse.json(index)
          : new HttpResponse(null, { status: 500 });
      }),
    );
    const list = await load("https://dl.example.test");
    vi.useFakeTimers({ toFake: ["Date"] });

    await list();
    up = true;
    expect(await list()).toMatchObject({ state: "ready" });
    up = false;
    vi.advanceTimersByTime(59_000);
    expect(await list()).toMatchObject({ state: "ready" });
    expect(reads).toBe(2);

    vi.advanceTimersByTime(2_000);
    expect(await list()).toEqual({ state: "unavailable" });
    expect(reads).toBe(3);
  });

  // The server may not write under `.next/cache`, where Next's own
  // fetch cache puts what it keeps.
  it("hands Next's fetch cache nothing to write", async () => {
    server.use(http.get(INDEX, () => HttpResponse.json(index)));
    const list = await load("https://dl.example.test");
    const asked = vi.spyOn(globalThis, "fetch");

    await list();

    expect(asked.mock.calls[0]?.[1]).toMatchObject({ cache: "no-store" });
    asked.mockRestore();
  });
});

describe("signingKeyUrlOf", () => {
  it("names the key at the root of the storage's origin, not in the product's folder", async () => {
    const { signingKeyUrlOf } = await import("../api/list-releases");

    expect(signingKeyUrlOf("https://dl.example.test/garam")).toBe(
      "https://dl.example.test/signing-key.asc",
    );
    // The control: a storage served at its origin's root names the same
    // place.
    expect(signingKeyUrlOf("https://dl.example.test")).toBe(
      "https://dl.example.test/signing-key.asc",
    );
  });
});
