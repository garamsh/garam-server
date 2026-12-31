import { beforeEach, describe, expect, it, vi } from "vitest";

import { RETURN_PATH_HEADER } from "@garam/platform-sdk-ts/return-path";

const sent = vi.hoisted(() => ({
  choice: undefined as string | undefined,
  path: "",
}));

vi.mock("server-only", () => ({}));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: () => (sent.choice ? { value: sent.choice } : undefined),
  }),
  headers: async () =>
    new Headers({
      "accept-language": "ko-KR,ko;q=0.9",
      [RETURN_PATH_HEADER]: sent.path,
    }),
}));

const { readLocale } = await import("@/lib/locale-server");

beforeEach(() => {
  sent.choice = undefined;
});

describe("the language of a request", () => {
  it.each([
    "/console/orgs/acme/members",
    "/console/orgs/acme/permissions/1?tab=versions",
    "/console/orgs/acme/settings",
  ])("is English on the console's %s until one is chosen", async (path) => {
    sent.path = path;
    expect(await readLocale()).toBe("en");

    sent.choice = "ko";
    expect(await readLocale()).toBe("ko");
  });

  it.each([
    "/console/account",
    "/console/in-app",
    "/console/orgs/acme",
    "/console/orgs/acme/cowork",
    "/console/chat",
  ])("follows the browser on %s", async (path) => {
    sent.path = path;
    expect(await readLocale()).toBe("ko");
  });
});
