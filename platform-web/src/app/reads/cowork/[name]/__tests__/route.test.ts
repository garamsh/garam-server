import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { GET } from "@/app/reads/cowork/[name]/route";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p-plan`;

function ask(name: string, args: unknown, from = "same-origin") {
  const url = new URL(`http://console.test/reads/cowork/${name}`);
  url.searchParams.set("args", JSON.stringify(args));
  return GET(new Request(url, { headers: { "sec-fetch-site": from } }), {
    params: Promise.resolve({ name }),
  });
}

/** Answers the one page and counts what reached the backend. */
function answerPage() {
  const reached = vi.fn();
  server.use(
    http.get(PAGE, () => {
      reached();
      return HttpResponse.json(coworkPage({ id: "p-plan", title: "Plan" }));
    }),
  );
  return reached;
}

describe("GET /reads/cowork/[name]", () => {
  it("answers a listed read as its action did, kept by nothing", async () => {
    answerPage();

    const response = await ask("getPage", ["acme", "p-plan"]);

    expect(response.status).toBe(200);
    expect(response.headers.get("cache-control")).toBe("no-store, private");
    expect(response.headers.get("access-control-allow-origin")).toBeNull();
    expect(await response.json()).toMatchObject({
      ok: true,
      value: { id: "p-plan" },
    });
  });

  it("hands on a refusal with its status", async () => {
    server.use(
      http.get(PAGE, () => problem(403, "permission_denied", "not yours")),
    );

    const response = await ask("getPage", ["acme", "p-plan"]);

    expect(await response.json()).toMatchObject({ ok: false, status: 403 });
  });

  it.each(["changePage", "toString", "../orgs"])(
    "refuses %s, which is no listed read",
    async (name) => {
      const response = await ask(name, ["acme", "p-plan"]);

      expect(response.status).toBe(404);
    },
  );

  it.each(["cross-site", "same-site"])(
    "refuses a %s request before reading",
    async (from) => {
      const reached = answerPage();

      const response = await ask("getPage", ["acme", "p-plan"], from);

      expect(response.status).toBe(403);
      expect(reached).not.toHaveBeenCalled();
    },
  );

  it("refuses arguments the read does not take", async () => {
    const response = await ask("getPage", ["acme"]);

    expect(response.status).toBe(400);
  });

  it("refuses an ID that would fold the backend's path", async () => {
    for (const id of [".", ".."]) {
      const response = await ask("getPage", ["acme", id]);

      expect(response.status).toBe(400);
    }
  });

  it("answers 401 where the backend takes no session", async () => {
    server.use(
      http.get(PAGE, () => problem(401, "unauthenticated", "sign in")),
    );

    const response = await ask("getPage", ["acme", "p-plan"]);

    expect(response.status).toBe(401);
    expect(await response.json()).toEqual({ ok: false, status: 401 });
  });
});
