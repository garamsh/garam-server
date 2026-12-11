import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { server } from "@/testing/setup";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

async function route(releasesUrl: string) {
  vi.resetModules();
  vi.stubEnv("GARAM_RELEASES_URL", releasesUrl);
  return (await import("../route")).GET;
}

describe("GET /releases", () => {
  it("answers 503 while the storage is unset", async () => {
    const GET = await route("");
    expect((await GET()).status).toBe(503);
  });

  it("answers 503 when the storage is down, beside the 200 it gives when up", async () => {
    const GET = await route("https://dl.example.test");
    server.use(
      http.get(
        "https://dl.example.test/index.json",
        () => new HttpResponse(null, { status: 502 }),
      ),
    );
    expect((await GET()).status).toBe(503);
    server.use(
      http.get("https://dl.example.test/index.json", () =>
        HttpResponse.json({ releases: [] }),
      ),
    );
    expect((await GET()).status).toBe(200);
  });

  it("adds each file's address", async () => {
    const GET = await route("https://dl.example.test");
    server.use(
      http.get("https://dl.example.test/index.json", () =>
        HttpResponse.json({
          releases: [
            {
              version: "0.1.0",
              prerelease: false,
              date: "2026-12-12T00:00:00Z",
              files: [
                {
                  name: "garam.deb",
                  product: "garam",
                  kind: "deb",
                  size: 1,
                  sha256: "c".repeat(64),
                  signature: "garam.deb.sig",
                },
              ],
            },
          ],
        }),
      ),
    );
    const body = await (await GET()).json();
    expect(body.releases[0].files[0].url).toBe(
      "https://dl.example.test/0.1.0/garam.deb",
    );
    expect(body.releases[0].files[0].signatureUrl).toBe(
      "https://dl.example.test/0.1.0/garam.deb.sig",
    );
  });
});
