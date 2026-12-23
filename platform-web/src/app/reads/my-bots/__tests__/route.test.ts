import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { GET } from "@/app/reads/my-bots/route";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const BOTS = `${API_URL}/v1/me/bots`;

const ask = (from = "same-origin") =>
  GET(
    new Request("http://console.test/reads/my-bots", {
      headers: { "sec-fetch-site": from },
    }),
  );

describe("GET /reads/my-bots", () => {
  it("answers the person's bots, kept by nothing", async () => {
    server.use(http.get(BOTS, () => HttpResponse.json({ bots: [] })));

    const response = await ask();

    expect(response.status).toBe(200);
    expect(response.headers.get("cache-control")).toBe("no-store, private");
    expect(await response.json()).toEqual([]);
  });

  it("refuses a request another site started, reaching nothing", async () => {
    const reached = vi.fn();
    server.use(
      http.get(BOTS, () => {
        reached();
        return HttpResponse.json({ bots: [] });
      }),
    );

    const response = await ask("cross-site");

    expect(response.status).toBe(403);
    expect(response.headers.get("cache-control")).toBe("no-store, private");
    expect(reached).not.toHaveBeenCalled();
  });

  it("answers 401 for a session the backend does not take", async () => {
    server.use(http.get(BOTS, () => problem(401, "unauthenticated", "over")));

    const response = await ask();

    expect(response.status).toBe(401);
    expect(await response.json()).toBeNull();
  });
});
