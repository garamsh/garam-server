import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import ConsolePage from "@/app/console/page";
import { API_URL, acme } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const chosen = vi.hoisted(() => ({ value: undefined as string | undefined }));

vi.mock("next/headers", async (original) => ({
  ...(await original<typeof import("next/headers")>()),
  cookies: async () => ({
    get: (name: string) =>
      name === "garam_org" && chosen.value !== undefined
        ? { name, value: chosen.value }
        : { name, value: "session" },
  }),
}));

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

function answer(...slugs: string[]) {
  server.use(
    http.get(`${API_URL}/v1/orgs`, () =>
      HttpResponse.json({
        organizations: slugs.map((slug) => ({
          ...acme,
          grn: `grn:${slug}/iam/organization/${slug}`,
          name: slug,
        })),
      }),
    ),
  );
}

describe("the console's first address", () => {
  it.each([
    ["the only organization", ["acme"], undefined, "/console/orgs/acme"],
    ["the last opened one", ["acme", "beta"], "beta", "/console/orgs/beta"],
    ["the list where none is known", ["acme", "beta"], "gone", "/console/orgs"],
    ["the list for a caller with none", [], undefined, "/console/orgs"],
  ])("opens %s", async (_name, slugs, last, to) => {
    chosen.value = last;
    answer(...slugs);

    await expect(ConsolePage()).rejects.toThrow(
      new RegExp(`^NEXT_REDIRECT:${to}$`),
    );
  });
});
