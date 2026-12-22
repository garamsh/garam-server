import { describe, expect, it, vi } from "vitest";

import { chooseOrg } from "@/app/console/_components/chosen-org";
import { CHOSEN_ORG_COOKIE } from "@/lib/chosen-org";

const jar = vi.hoisted(() => ({ chosen: undefined as string | undefined }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === CHOSEN_ORG_COOKIE && jar.chosen
        ? { value: jar.chosen }
        : undefined,
  }),
}));

const orgs = [
  { slug: "acme", name: "Acme" },
  { slug: "beta", name: "Beta" },
];

describe("the organization a screen of none shows", () => {
  it("is the one last opened", async () => {
    jar.chosen = "beta";
    expect(await chooseOrg(orgs)).toBe("beta");
  });

  it("is the first where the caller has left the one last opened", async () => {
    jar.chosen = "gone";
    expect(await chooseOrg(orgs)).toBe("acme");
  });

  it("is none for a caller in no organization, whatever the cookie says", async () => {
    jar.chosen = "beta";
    expect(await chooseOrg([])).toBeNull();
  });
});
