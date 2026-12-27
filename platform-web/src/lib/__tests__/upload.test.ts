import { afterEach, describe, expect, it, vi } from "vitest";

import { forwardUpload } from "@/lib/upload";
import { MAX_FILE_BYTES } from "@/lib/upload-limits";
import { problem } from "@/testing/mocks/problem";

vi.mock("server-only", () => ({}));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const path = (name: string) => `/store/files?name=${name}`;
const post = (query: string, body: BodyInit, headers: HeadersInit = {}) =>
  new Request(`http://console.test/files${query}`, {
    method: "POST",
    body,
    headers,
  });

function answering(response: Response) {
  const fetch = vi.fn<typeof globalThis.fetch>(async () => response);
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

afterEach(() => vi.unstubAllGlobals());

describe("forwardUpload", () => {
  it.each<Record<string, string>>([
    { "sec-fetch-site": "same-site" },
    { origin: "http://other.test", host: "console.test" },
  ])("answers a page of another origin 403 (%o)", async (headers) => {
    const fetch = answering(Response.json({}));

    const res = await forwardUpload(
      post("?name=a.pdf", "hello", headers),
      path,
    );

    expect(res.status).toBe(403);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("forwards a file as octet-stream and answers 201 with what the platform kept", async () => {
    const fetch = answering(Response.json({ id: "f1" }, { status: 201 }));

    const res = await forwardUpload(post("?name=a.pdf", "hello"), path);

    expect(res.status).toBe(201);
    expect(await res.json()).toEqual({ id: "f1" });
    const [url, init] = fetch.mock.calls[0]!;
    expect(String(url)).toContain("/store/files?name=a.pdf");
    expect(init?.method).toBe("POST");
    expect(new Headers(init?.headers).get("content-type")).toBe(
      "application/octet-stream",
    );
  });

  it("refuses a request with no name before the platform is asked", async () => {
    const fetch = answering(Response.json({}));

    const res = await forwardUpload(post("", "hello"), path);

    expect(res.status).toBe(400);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("refuses a file over the limit with 413 before the platform is asked", async () => {
    const fetch = answering(Response.json({}));
    const big = new Uint8Array(MAX_FILE_BYTES + 1);

    const res = await forwardUpload(post("?name=a.pdf", big), path);

    expect(res.status).toBe(413);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("refuses a file whose declared length is over the limit", async () => {
    const fetch = answering(Response.json({}));

    const res = await forwardUpload(
      post("?name=a.pdf", "x", {
        "content-length": String(MAX_FILE_BYTES + 1),
      }),
      path,
    );

    expect(res.status).toBe(413);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("passes the platform's 415 for a type it does not take", async () => {
    answering(problem(415, "unsupported_media_type", "no"));

    const res = await forwardUpload(post("?name=a.exe", "MZ"), path);

    expect(res.status).toBe(415);
    expect((await res.json()).status).toBe("error");
  });
});
