import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import LeftOutPage from "@/app/console/orgs/[org]/settings/data/[export]/page";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("next/navigation", async (original) => ({
  ...(await original<typeof import("next/navigation")>()),
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  usePathname: () => "/console/orgs/acme/settings/data/e1",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const PASSED = `${API_URL}/v1/orgs/acme/exports/e1/passed`;

const draw = (query: Record<string, string> = {}) =>
  renderServerComponent(
    LeftOutPage({
      params: Promise.resolve({ org: "acme", export: "e1" }),
      searchParams: Promise.resolve(query),
    }),
  );

describe("what one file of the company's data lacks", () => {
  it("lists each by its kind, its title and what opens it", async () => {
    const page = "grn:acme/iam/document/p1";
    server.use(
      http.get(PASSED, () =>
        HttpResponse.json({
          passed: [
            { kind: "file", id: "p1", link: page, title: "Plan.pdf" },
            { kind: "comment", id: "c1", link: `${page}#comment=c1` },
            {
              kind: "task",
              id: "t1",
              link: "grn:acme/iam/task/t1",
              title: "Pay rent",
            },
            { kind: "drawing", id: "d1" },
          ],
          nextPageToken: "n/1",
        }),
      ),
    );
    await draw();

    const rows = screen
      .getAllByRole("listitem")
      .map((row) => [
        row.textContent,
        row.querySelector("a")?.getAttribute("href"),
      ]);
    expect(rows).toEqual([
      ["Plan.pdfFile", "/console/orgs/acme/cowork/p1"],
      [
        "No title you can seeComment",
        "/console/orgs/acme/cowork/p1?comment=c1",
      ],
      ["Pay rentTask", undefined],
      ["No title you can seeSomething else", undefined],
    ]);
    expect(screen.getByRole("link", { name: "Next" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/settings/data/e1?after=n%2F1",
    );
    expect(screen.getByRole("link", { name: "Company data" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/settings/data",
    );
  });

  it("reads the page the address names", async () => {
    server.use(
      http.get(PASSED, ({ request }) =>
        HttpResponse.json({
          passed: [
            {
              kind: "file",
              id: "x",
              title: new URL(request.url).searchParams.get("pageToken"),
            },
          ],
        }),
      ),
    );
    await draw({ after: "n/1" });

    expect(screen.getByRole("listitem")).toHaveTextContent("n/1");
    expect(screen.queryByRole("link", { name: "Next" })).toBeNull();
  });

  it("is no page for who is no owner", async () => {
    server.use(http.get(PASSED, () => problem(403, "permission_denied", "no")));

    await expect(draw()).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
