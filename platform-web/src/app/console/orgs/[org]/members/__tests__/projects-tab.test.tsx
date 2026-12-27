import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import MembersPage from "@/app/console/orgs/[org]/members/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/members",
  useSearchParams: () => new URLSearchParams("tab=projects"),
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const ALICE = aliceMembership.userGrn;
const BOB = "grn:root/iam/user/bob";
const BOT = "grn:root/iam/bot/helper";
const DESIGN = "grn:root/iam/group/design";

const at = (path: string) => `${API_URL}/v1/orgs/acme/${path}`;
const project = (slug: string, name: string) => ({
  grn: `grn:root/iam/project/${slug}`,
  name,
  orgGrn: "grn:root/iam/org/acme",
  roles: [],
});
const holds = (path: string, ...grns: string[]) =>
  http.get(at(`${path}/members`), () =>
    HttpResponse.json(grns.map((memberGrn) => ({ memberGrn }))),
  );
const refuse = (path: string) =>
  http.get(at(path), () => problem(403, "permission_denied", "no"));

beforeEach(() => {
  server.use(
    http.get(at("projects"), () =>
      HttpResponse.json({
        projects: [project("web", "Web"), project("ads", "Ads")],
      }),
    ),
    http.get(at("members"), () =>
      HttpResponse.json([
        aliceMembership,
        { userGrn: BOB, nickname: "Bob", role: "member", since: "2026-01-03" },
      ]),
    ),
    http.get(at("groups"), () =>
      HttpResponse.json({
        groups: [
          {
            grn: DESIGN,
            name: "Design",
            orgGrn: "grn:root/iam/org/acme",
            parent: "grn:root/iam/org/acme",
            path: [],
            roles: [],
            grants: [],
          },
        ],
      }),
    ),
    // Alice is named herself and is in the team as well.
    holds("projects/web", DESIGN, ALICE, BOT),
    holds("projects/ads"),
    holds("groups/design", ALICE, BOB),
  );
});

function renderTab() {
  return renderServerComponent(
    MembersPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({ tab: "projects" }),
    }),
    { wrapper: TooltipProvider },
  );
}

const cells = (name: string) =>
  within(screen.getByRole("link", { name }).closest("tr")!)
    .getAllByRole("cell")
    .map((cell) => cell.textContent);

describe("the projects tab", () => {
  it("counts each person and bot once, teams opened", async () => {
    await renderTab();

    expect(cells("Web").slice(0, 4)).toEqual([
      "Web",
      "Design, Alice",
      "2",
      "1",
    ]);
    expect(cells("Ads").slice(0, 4)).toEqual(["Ads", "None", "None", "None"]);
    expect(screen.getByRole("link", { name: "Web" }).getAttribute("href")).toBe(
      "/console/orgs/acme/projects/web",
    );
    const tabs = screen.getByRole("navigation", { name: "Members" });
    expect(
      within(tabs).getByRole("link", { current: "page" }).textContent,
    ).toBe("Projects2");
  });

  it("does not count short where a team was not read", async () => {
    server.use(refuse("groups/design/members"));
    await renderTab();

    expect(cells("Web")[1]).toBe("Could not load");
  });

  it("does not name short where the people were not read", async () => {
    server.use(refuse("members"));
    await renderTab();

    expect(cells("Web").slice(1, 4)).toEqual(["Could not load", "2", "1"]);
  });

  it("is open to whoever may not look through the people", async () => {
    server.use(answerPermissionChecks(() => "deny"));
    await renderTab();

    expect(screen.getByRole("link", { name: "Web" })).toBeDefined();
    expect(screen.queryByRole("button", { name: "Create project" })).toBeNull();
  });

  it("looks through the names and turns their order over", async () => {
    const user = userEvent.setup();
    await renderTab();
    const names = () =>
      screen
        .getAllByRole("row")
        .slice(1)
        .map((row) => within(row).getAllByRole("cell")[0].textContent);

    expect(names()).toEqual(["Ads", "Web"]);
    await user.click(screen.getByRole("button", { name: "Name" }));
    expect(names()).toEqual(["Web", "Ads"]);

    await user.type(
      screen.getByRole("searchbox", { name: "Find a project" }),
      "ad",
    );
    expect(names()).toEqual(["Ads"]);
  });
});
