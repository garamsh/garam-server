import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import SharedPage from "@/app/console/shared/[share]/page";
import SharedWithMePage from "@/app/console/shared/page";
import PublishedPage from "@/app/p/[token]/page";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/shared",
}));

const COPY = {
  share: "s-copy",
  kind: "copy",
  owner: "grn:root/iam/user/ada",
  ownerName: "Ada",
  name: "Diary",
  version: 4,
  role: "edit",
  changedAt: "2026-12-13T09:00:00Z",
  sharedAt: "2026-12-13T09:00:00Z",
  comments: [],
};
const NODE = {
  ...COPY,
  share: "s-node",
  kind: "node",
  org: "acme",
  orgName: "Acme",
  name: "Recovery",
  role: "comment",
};

describe("the pages shared with me", () => {
  it("lists each with where it is from and what I may do", async () => {
    server.use(
      http.get(`${API_URL}/me/cowork/shared`, () =>
        HttpResponse.json({ pages: [COPY, NODE] }),
      ),
    );
    await renderServerComponent(SharedWithMePage());
    expect(screen.getByRole("link", { name: "Diary" })).toHaveAttribute(
      "href",
      "/console/shared/s-copy",
    );
    expect(screen.getByText(/From Ada/)).toBeVisible();
    expect(screen.getByText(/From Acme/)).toBeVisible();
  });

  it("reads a personal page's copy, with Edit where its owner allowed it", async () => {
    server.use(
      http.get(`${API_URL}/me/cowork/shared/s-copy`, () =>
        HttpResponse.json({
          ...COPY,
          body: "day one",
          comments: [
            {
              id: "c-1",
              author: "grn:acme/iam/bot/loa",
              name: "Loa",
              bot: true,
              body: "noted",
              at: "2026-12-13T09:00:00Z",
            },
          ],
        }),
      ),
    );
    await renderServerComponent(
      SharedPage({ params: Promise.resolve({ share: "s-copy" }) }),
    );
    expect(screen.getByText("day one")).toBeVisible();
    expect(screen.getByRole("button", { name: "Edit" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Export" })).toBeVisible();
    const said = within(screen.getByRole("region", { name: "Comments" }));
    expect(said.getByText("Loa (bot)")).toBeVisible();
  });
});

describe("a published page", () => {
  it("shows the page the platform rendered, with no session", async () => {
    server.use(
      http.get(`${API_URL}/published/tok-123`, () =>
        HttpResponse.json({
          name: "Recovery",
          orgName: "Acme",
          html: "<h2>Steps</h2><p>Rebuild</p>",
          changedAt: "2026-12-13T09:00:00Z",
        }),
      ),
    );
    await renderServerComponent(
      PublishedPage({ params: Promise.resolve({ token: "tok-123" }) }),
    );
    expect(screen.getByRole("heading", { name: "Recovery" })).toBeVisible();
    expect(screen.getByRole("heading", { name: "Steps" })).toBeVisible();
  });

  it("is not found once unpublished", async () => {
    server.use(
      http.get(`${API_URL}/published/gone`, () =>
        HttpResponse.json(
          { kind: "not_found", message: "no" },
          { status: 404 },
        ),
      ),
    );
    await expect(
      PublishedPage({ params: Promise.resolve({ token: "gone" }) }),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
