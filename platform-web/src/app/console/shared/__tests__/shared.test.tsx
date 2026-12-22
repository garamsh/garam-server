import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import SharedPage from "@/app/console/shared/[share]/page";
import SharedWithMePage from "@/app/console/shared/page";
import PublishedPage from "@/app/p/[token]/page";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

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
      http.get(`${API_URL}/v1/me/cowork/shared`, () =>
        HttpResponse.json({ pages: [COPY, NODE] }),
      ),
    );
    await renderServerComponent(SharedWithMePage());
    expect(screen.getByRole("link", { name: "Diary" })).toHaveAttribute(
      "href",
      "/console/documents/s-copy",
    );
    expect(screen.getByText(/From Ada/)).toBeVisible();
    expect(screen.getByText(/From Acme/)).toBeVisible();
  });

  it("reads a personal page's copy, with Edit where its owner allowed it", async () => {
    server.use(
      http.get(`${API_URL}/v1/me/cowork/shared/s-copy`, () =>
        HttpResponse.json({
          ...COPY,
          body: "day one",
        }),
      ),
      http.get(`${API_URL}/v1/me/cowork/shared/s-copy/comments`, () =>
        problem(404, "not_found", "no"),
      ),
    );
    await renderServerComponent(
      SharedPage({
        params: Promise.resolve({ share: "s-copy" }),
        searchParams: Promise.resolve({}),
      }),
    );
    expect(screen.getByText("day one")).toBeVisible();
    expect(screen.getByRole("button", { name: "Edit" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Export" })).toBeVisible();
  });
});

describe("a team's page shared with me", () => {
  it.each([
    ["manage", true],
    ["edit", true],
    ["comment", false],
  ])("to %s offers Edit: %s", async (role, offered) => {
    server.use(
      http.get(`${API_URL}/v1/me/cowork/shared/s-node`, () =>
        HttpResponse.json({ ...NODE, role, body: "rebuild" }),
      ),
      http.get(`${API_URL}/v1/me/cowork/shared/s-node/comments`, () =>
        problem(404, "not_found", "no"),
      ),
    );
    await renderServerComponent(
      SharedPage({
        params: Promise.resolve({ share: "s-node" }),
        searchParams: Promise.resolve({}),
      }),
    );
    expect(screen.queryByRole("button", { name: "Edit" }) !== null).toBe(
      offered,
    );
  });
});

describe("a published page", () => {
  it("shows the page the platform rendered, with no session", async () => {
    server.use(
      http.get(`${API_URL}/v1/published/tok-123`, () =>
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
      http.get(`${API_URL}/v1/published/gone`, () =>
        problem(404, "not_found", "no"),
      ),
    );
    await expect(
      PublishedPage({ params: Promise.resolve({ token: "gone" }) }),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
