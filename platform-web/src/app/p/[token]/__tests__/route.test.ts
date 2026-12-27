import { http, HttpResponse } from "msw";
import { describe, expect, it, vi } from "vitest";

import { server } from "@/testing/setup";

import { GET } from "../route";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const read = () =>
  GET(new Request("http://console.garam.localhost:3000/p/tok"), {
    params: Promise.resolve({ token: "tok" }),
  });

const answering = (body: object, status = 200) =>
  server.use(
    http.get("http://localhost:8080/v1/published/tok", () =>
      HttpResponse.json(body, { status }),
    ),
  );

const PAGE = {
  name: "Plans <script>alert(1)</script>",
  orgName: "Acme & Co",
  html: "<p>Ship it on Monday</p>",
  changedAt: "2026-12-27T00:00:00Z",
};

describe("a published page", () => {
  it("is a document with no script, its names written as text", async () => {
    answering(PAGE);

    const response = await read();
    const html = await response.text();

    expect(response.status).toBe(200);
    expect(response.headers.get("content-type")).toBe(
      "text/html; charset=utf-8",
    );
    expect(html).not.toContain("<script");
    expect(html).toContain("Plans &lt;script&gt;");
    expect(html).toContain("Acme &amp; Co");
    expect(html).toContain("<p>Ship it on Monday</p>");
  });

  it("says a link that leads nowhere is not found", async () => {
    answering({ code: "not_found", detail: "no" }, 404);

    expect((await read()).status).toBe(404);
  });

  it("says where it could not be read just now", async () => {
    server.use(
      http.get("http://localhost:8080/v1/published/tok", () =>
        HttpResponse.error(),
      ),
    );

    const response = await read();

    expect(response.status).toBe(502);
    expect(await response.text()).toContain("could not be read just now");
  });
});
