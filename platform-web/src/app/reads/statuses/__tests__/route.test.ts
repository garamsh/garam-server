import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { GET } from "@/app/reads/statuses/route";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const PRESENCE = `${API_URL}/v1/orgs/acme/presence`;

function ask(org = "acme", from = "same-origin") {
  return GET(
    new Request(`http://console.test/reads/statuses?org=${org}`, {
      headers: { "sec-fetch-site": from },
    }),
  );
}

/** Answers that no one is listed, and counts what reached the backend. */
function answerPresence() {
  const reached = vi.fn();
  server.use(
    http.get(PRESENCE, () => {
      reached();
      return HttpResponse.json({ entries: [] });
    }),
  );
  return reached;
}

describe("GET /reads/statuses", () => {
  it("answers who stands how, kept by nothing and shared with no site", async () => {
    answerPresence();

    const response = await ask();

    expect(response.status).toBe(200);
    expect(response.headers.get("cache-control")).toBe("no-store, private");
    expect(response.headers.get("access-control-allow-origin")).toBeNull();
    expect(await response.json()).toEqual({});
  });

  it("answers null where the caller may not ask", async () => {
    server.use(
      http.get(PRESENCE, () => problem(403, "permission_denied", "no")),
    );

    expect(await (await ask()).json()).toBeNull();
  });

  it.each(["cross-site", "same-site"])(
    "refuses a %s request before reading",
    async (from) => {
      const reached = answerPresence();

      expect((await ask("acme", from)).status).toBe(403);
      expect(reached).not.toHaveBeenCalled();
    },
  );

  it("answers 401 to a session the backend does not take", async () => {
    server.use(
      http.get(PRESENCE, () => problem(401, "unauthenticated", "sign in")),
    );

    expect((await ask()).status).toBe(401);
  });
});
