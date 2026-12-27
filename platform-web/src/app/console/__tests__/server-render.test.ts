import { HttpResponse, http } from "msw";
import { renderToString } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import SharedPage from "@/app/console/shared/[share]/page";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => "/console",
  useSearchParams: () => new URLSearchParams(),
}));

// A test in Node: there is no document, as there is none where Next
// draws a page before the browser has it.
describe("a page with a body, drawn on the server", () => {
  it("draws a shared page without the body's Markdown", async () => {
    server.use(
      http.get(`${API_URL}/v1/me/cowork/shared/s-copy`, () =>
        HttpResponse.json({
          share: "s-copy",
          kind: "copy",
          owner: "grn:root/iam/user/ada",
          ownerName: "Ada",
          name: "Diary",
          body: "# Head\n\n**plain**",
          version: 1,
          role: "comment",
          changedAt: "2026-12-13T09:00:00Z",
          sharedAt: "2026-12-13T09:00:00Z",
          comments: [],
          commentsState: { open: 0, revision: 0 },
        }),
      ),
      http.get(`${API_URL}/v1/me/cowork/shared/s-copy/comments`, () =>
        HttpResponse.json({ comments: [], threads: [] }),
      ),
    );

    const html = renderToString(
      await SharedPage({
        params: Promise.resolve({ share: "s-copy" }),
        searchParams: Promise.resolve({ comment: "c-1" }),
      }),
    );

    expect(html).toContain("Loading");
    expect(html).not.toContain("# Head");
    expect(html).not.toContain("**plain**");
  });

  // It holds its lines until the browser has the page, so the server
  // draws the wait and no part of the editor.
  it("draws an organization's page", async () => {
    answerCowork([
      coworkPage({ id: "p-plan", title: "Plan", body: "Ship it on Monday" }),
    ]);

    const html = renderToString(
      await CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "p-plan" }),
        searchParams: Promise.resolve({}),
      }),
    );

    expect(html).toContain("Loading");
  });
});
