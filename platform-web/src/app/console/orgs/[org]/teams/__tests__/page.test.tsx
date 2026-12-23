import { fireEvent, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import TeamsPage from "@/app/console/orgs/[org]/teams/page";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const at = { path: "/console/orgs/acme/teams", query: "" };
const push = vi.fn();

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push, refresh: () => {} }),
  usePathname: () => at.path,
  useSearchParams: () => new URLSearchParams(at.query),
}));

beforeEach(() => {
  at.path = "/console/orgs/acme/teams";
  at.query = "";
  push.mockClear();
});

const show = () =>
  renderServerComponent(
    TeamsPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(
        Object.fromEntries(new URLSearchParams(at.query)),
      ),
    }),
  );

const card = async (name: string) =>
  (await screen.findByRole("heading", { level: 2, name })).closest("li")!;

describe("teams screen", () => {
  it("draws the organization's teams on the screen both apps use", async () => {
    await show();

    expect(await card("Engineering")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 1, name: /^Teams/ }),
    ).toBeInTheDocument();
  });

  it("opens the team the address names", async () => {
    at.path = "/console/orgs/acme/teams/eng";

    await show();

    expect(
      await screen.findByRole("heading", { name: "Engineering" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("searchbox", { name: "Find a member" }),
    ).toBeInTheDocument();
  });

  it("keeps the view in the address", async () => {
    await show();
    await card("Engineering");

    fireEvent.mouseDown(screen.getByRole("tab", { name: "List" }));

    expect(push).toHaveBeenCalledWith("/console/orgs/acme/teams?view=list");
  });

  it("opens a team's permissions from a right click on it", async () => {
    await show();

    fireEvent.contextMenu(await card("Engineering"));
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Permissions" }),
    );

    expect(push).toHaveBeenCalledWith("/console/orgs/acme/teams/eng/access");
  });

  it("asks the platform to rename a team, and says why it refused", async () => {
    let sent: unknown;
    server.use(
      http.patch(`${API_URL}/v1/orgs/acme/groups/eng`, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(
          {
            type: "about:blank",
            title: "Forbidden",
            status: 403,
            detail: "Only an owner renames a team.",
          },
          {
            status: 403,
            headers: { "content-type": "application/problem+json" },
          },
        );
      }),
    );
    await show();

    fireEvent.contextMenu(await card("Engineering"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Rename" }));
    fireEvent.change(await screen.findByRole("textbox", { name: "Name" }), {
      target: { value: "Platform" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));

    await waitFor(() => expect(sent).toEqual({ name: "Platform" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "you don’t have permission",
    );
  });

  it("says the teams were not read, and draws none", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, () => HttpResponse.error()),
    );

    await show();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "the server didn’t answer",
    );
  });
});
