import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import ConsolePage from "@/app/console/page";
import { API_URL, acme } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const beta = { ...acme, grn: "grn:root/iam/org/beta", name: "Beta" };

function orgs(list: unknown[]) {
  server.use(
    http.get(`${API_URL}/v1/orgs`, () =>
      HttpResponse.json({ organizations: list }),
    ),
  );
}

/** The test's cookie jar answers every name with a session token. */
describe("signing in", () => {
  it("opens the caller's only organization", async () => {
    orgs([acme]);
    await expect(ConsolePage()).rejects.toThrow(
      /^NEXT_REDIRECT:\/console\/orgs\/acme$/,
    );
  });

  it("shows the list where which of several was last opened is not known", async () => {
    orgs([acme, beta]);
    await expect(ConsolePage()).rejects.toThrow(
      /^NEXT_REDIRECT:\/console\/orgs$/,
    );
  });

  it("shows the list where the organizations were not read", async () => {
    server.use(http.get(`${API_URL}/v1/orgs`, () => HttpResponse.error()));
    await expect(ConsolePage()).rejects.toThrow(
      /^NEXT_REDIRECT:\/console\/orgs$/,
    );
  });
});
