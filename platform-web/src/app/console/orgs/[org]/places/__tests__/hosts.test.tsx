import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PlacesPage from "@/app/console/orgs/[org]/places/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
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

const PREPARED = JSON.stringify({
  requestId: "host-7f3a",
  secretSha256: "a".repeat(64),
});

function renderHosts() {
  return renderServerComponent(
    PlacesPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({}),
    }),
    { wrapper: TooltipProvider },
  );
}

/** Opens the approval dialog and fills it as a person would. */
async function approve(
  user: ReturnType<typeof userEvent.setup>,
  prepared: string,
) {
  await user.click(screen.getByRole("button", { name: "Add a PC" }));
  const dialog = screen.getByRole("alertdialog", { name: "Add a PC" });
  await user.click(
    within(dialog).getByRole("textbox", {
      name: "What garam standalone prepare printed",
    }),
  );
  await user.paste(prepared);
  await user.type(
    within(dialog).getByRole("textbox", { name: "Host name" }),
    "build-09",
  );
  await user.click(
    within(dialog).getByRole("button", { name: "Approve host" }),
  );
  return dialog;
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

  it("approves a host from what prepare printed, sending its fields alone", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/orgs/acme/agent-enrollments`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    const user = userEvent.setup();
    await renderHosts();

    await approve(user, PREPARED);

    expect(await screen.findByText("Approved build-09")).toBeInTheDocument();
    expect(sent).toEqual([
      expect.objectContaining({
        requestId: "host-7f3a",
        secretSha256: "a".repeat(64),
        hostName: "build-09",
        placement: "standalone",
      }),
    ]);
    // Within the server's limit of a day, and an hour by default.
    const { expiresAt } = sent[0] as { expiresAt: string };
    const lasts = Date.parse(expiresAt) - Date.now();
    expect(lasts).toBeGreaterThan(55 * 60_000);
    expect(lasts).toBeLessThanOrEqual(60 * 60_000);
  });

  it("refuses a paste that is not prepare's, and says nothing pasted back", async () => {
    let posted = 0;
    server.use(
      http.post(`${API_URL}/orgs/acme/agent-enrollments`, () => {
        posted += 1;
        return HttpResponse.json({}, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    await renderHosts();

    const dialog = await approve(
      user,
      JSON.stringify({ requestId: "host-7f3a", secret: "s3cr3t-value" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      REFUSAL_COPY.preparedUnreadable,
    );
    expect(dialog).not.toHaveTextContent("s3cr3t-value");
    expect(posted).toBe(0);
  });

  it("refuses a field prepare does not print, beside every field it does", async () => {
    let posted = 0;
    server.use(
      http.post(`${API_URL}/orgs/acme/agent-enrollments`, () => {
        posted += 1;
        return HttpResponse.json({}, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    await renderHosts();

    // Every field prepare prints is valid here, so the extra one alone
    // is what is refused.
    const dialog = await approve(
      user,
      JSON.stringify({ ...JSON.parse(PREPARED), bootstrap: "kept-on-host" }),
    );

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      REFUSAL_COPY.preparedUnreadable,
    );
    expect(posted).toBe(0);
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

  it("keeps adding and cancelling on the page, inactive, where the server denies iam:bot.enroll", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.enroll" ? "deny" : "allow",
      ),
    );

    await renderHosts();

    for (const name of ["Add a PC", "Cancel"]) {
      const button = screen.getByRole("button", { name });
      expect(button).toHaveAttribute("aria-disabled", "true");
      expect(button).toHaveAccessibleDescription(
        "No policy lets you manage PCs.",
      );
    }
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
