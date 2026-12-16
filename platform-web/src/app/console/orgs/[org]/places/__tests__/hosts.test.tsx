import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PlacesPage from "@/app/console/orgs/[org]/places/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  answerPermissionChecks,
  buildHost,
  fieldBot,
  pendingApproval,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/places",
  useRouter: () => ({ refresh: () => {} }),
}));

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// Radix Select measures with ResizeObserver, which jsdom lacks.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

function renderHosts() {
  return renderServerComponent(
    PlacesPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({}),
    }),
    { wrapper: TooltipProvider },
  );
}

describe("the places list's PCs", () => {
  it("lists a PC, a join request waiting and an app instance, each with one state and no identifier", async () => {
    await renderHosts();

    const places = screen.getByRole("table", { name: "Places" });
    const pc = within(places).getByText(buildHost.hostName).closest("tr");
    expect(pc).toHaveTextContent("Joined· last activated");
    expect(
      within(pc!).getByRole("link", { name: "Runs 1 bot" }),
    ).toHaveAttribute("href", "/console/orgs/acme/agents/9f2ac1b40d8e7a35");
    expect(pc).toHaveTextContent("Isolation not reported");
    expect(pc).not.toHaveTextContent("by accepting the request");
    expect(places).not.toHaveTextContent("9f2ac1b40d8e7a35");
    expect(places).not.toHaveTextContent("epoch");
    const join = within(places)
      .getByText(pendingApproval.hostName)
      .closest("tr");
    expect(join).toHaveTextContent("Waiting for the PC· expires");
    expect(join).toHaveTextContent("Runs 0 bots");
    expect(
      within(places).getByRole("link", { name: fieldBot.name }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/apps/garam-bot-connector/i-1a2b3c",
    );
  });

  it("says an app instance list was refused, and counts no places", async () => {
    server.use(
      http.get(
        `${API_URL}/orgs/acme/installations/garam-bot-connector/instances`,
        () =>
          HttpResponse.json(
            { kind: "permission_denied", message: "no" },
            { status: 403 },
          ),
      ),
    );

    await renderHosts();

    expect(
      screen.getByText("You can't view this organization's app places"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 1, name: /Places/ }),
    ).toHaveTextContent(/^Places$/);
  });

  it("cancels a join request after saying what ends, and offers no stop on a PC's row", async () => {
    const withdrawn: string[] = [];
    server.use(
      http.delete(
        `${API_URL}/orgs/acme/agent-enrollments/:id`,
        ({ params }) => {
          withdrawn.push(String(params.id));
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    const user = userEvent.setup();
    await renderHosts();

    expect(screen.queryByRole("button", { name: /Revoke/ })).toBeNull();
    await user.click(
      screen.getByRole("button", {
        name: `Cancel the join request from ${pendingApproval.hostName}`,
      }),
    );
    const dialog = screen.getByRole("alertdialog");
    expect(
      within(dialog).getByRole("button", { name: "Keep request" }),
    ).toHaveFocus();
    await user.click(
      within(dialog).getByRole("button", { name: "Cancel join request" }),
    );

    await vi.waitFor(() => expect(withdrawn).toEqual([pendingApproval.id]));
  });

  it("keeps cancelling on the page, inactive, where the server denies iam:bot.enroll", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.enroll" ? "deny" : "allow",
      ),
    );

    await renderHosts();

    const button = screen.getByRole("button", { name: "Cancel" });
    expect(button).toHaveAttribute("aria-disabled", "true");
    expect(button).toHaveAccessibleDescription(
      "No policy lets you manage PCs.",
    );
  });

  it("says a refused list rather than none", async () => {
    server.use(
      http.get(`${API_URL}/orgs/acme/agent-supervisors`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );

    await renderHosts();

    expect(
      screen.getByText("You can't view this organization's PCs"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Active")).not.toBeInTheDocument();
  });
});
