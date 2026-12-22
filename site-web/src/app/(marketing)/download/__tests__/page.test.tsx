import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { requestHeaders } from "@/testing/setup";

const asked = vi.hoisted(() => ({ connection: false, published: false }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/server", () => ({
  connection: async () => {
    asked.connection = true;
  },
}));
vi.mock("@/features/releases", () => ({
  listReleases: async () => {
    // The list is read only once the page has waited for a request.
    expect(asked.connection).toBe(true);
    return { state: "unavailable" };
  },
  isRepositoryPublished: async () => asked.published,
  distroOf: (agent: string) => (agent.includes("Fedora") ? "fedora" : null),
  InstallCommand: ({ distro }: { distro: string }) => <p>command {distro}</p>,
  ReleaseList: () => <p>file list</p>,
  SigningKey: () => null,
  signingKeyUrlOf: () => "",
}));

describe("the download page", () => {
  beforeEach(() => {
    asked.connection = false;
    asked.published = false;
    requestHeaders.set("user-agent", "Mozilla/5.0 (X11; Fedora; Linux)");
  });

  async function show() {
    const page = await import("../page");
    render(await page.default());
  }

  it("puts the install command first and folds the files away", async () => {
    asked.published = true;

    await show();

    expect(screen.getByText("command fedora")).toBeVisible();
    expect(screen.getByText("file list")).not.toBeVisible();
    expect(screen.getByText("Download package files")).toBeVisible();
  });

  it("is the file list alone while there is no repository", async () => {
    await show();

    expect(screen.queryByText(/^command/u)).toBeNull();
    expect(screen.queryByText("Download package files")).toBeNull();
    expect(screen.getByText("file list")).toBeVisible();
  });

  it("reads the release list at request time, so a build never bakes it", async () => {
    const page = await import("../page");

    await page.default();

    expect(asked.connection).toBe(true);
    // A revalidate window would have Next prerender the page at build.
    expect("revalidate" in page).toBe(false);
  });
});
