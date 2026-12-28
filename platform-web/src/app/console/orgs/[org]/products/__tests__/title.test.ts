import { describe, expect, it, vi } from "vitest";

const { listConsoleOrgs } = vi.hoisted(() => ({ listConsoleOrgs: vi.fn() }));

vi.mock("@/app/console/_components/console-orgs", () => ({ listConsoleOrgs }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const { productsMetadata } = await import("../_components/title");

const titled = async (role: string) => {
  listConsoleOrgs.mockResolvedValue({
    status: "ok",
    orgs: [{ slug: "acme", name: "Acme", role }],
  });
  return (await productsMetadata("acme")).title;
};

describe("the products tab's title", () => {
  it("is the garam console's for who manages the organization", async () => {
    expect(await titled("admin")).toBe("Products — garam console");
  });

  it("is the app's for a member, who reads them in the settings", async () => {
    expect(await titled("member")).toBe("Products — garam");
  });
});
