import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import OrgSettingsPage from "@/app/console/orgs/[org]/settings/page";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  acme,
  answerPermissionChecks,
  signedOut,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";
import { enter } from "@/testing/enter";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/settings",
  useSearchParams: () => new URLSearchParams(),
}));
// `revalidatePath` needs a request scope the test does not run in.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

function params(org: string) {
  return { params: Promise.resolve({ org }) };
}

const refused = (status: number) => problem(status, "permission_denied", "no");

const ORG = `${API_URL}/v1/orgs/acme`;

const changeName = () => screen.queryByRole("button", { name: "Change" });

const deleteButton = () =>
  screen.queryByRole("button", { name: "Delete organization" });

/** Records every change sent, and answers as garam does. */
function recordChanges() {
  const sent: unknown[] = [];
  server.use(
    http.patch(ORG, async ({ request }) => {
      const body = (await request.json()) as object;
      sent.push(body);
      return HttpResponse.json({ ...acme, ...body });
    }),
  );
  return sent;
}

/** Opens the name row and saves `to` as the organization's name. */
async function rename(to: string) {
  const user = userEvent.setup();
  await renderServerComponent(OrgSettingsPage(params("acme")));
  await user.click(screen.getByRole("button", { name: "Change" }));
  const field = screen.getByRole("textbox", { name: "Name" });
  await user.clear(field);
  await enter(user, field, to);
  await user.click(screen.getByRole("button", { name: "Save" }));
  return { user, field };
}

describe("organization settings", () => {
  it("shows the name and the address, and the way to delete", async () => {
    const { container } = await renderServerComponent(
      OrgSettingsPage(params("acme")),
    );

    expect(
      screen.getByRole("heading", { level: 1, name: "General" }),
    ).toBeInTheDocument();
    const facts = screen.getByRole("region", { name: "Organization" });
    expect(within(facts).getByText("Acme")).toBeInTheDocument();
    expect(within(facts).getByText("garam.sh/acme")).toBeInTheDocument();
    const closing = screen.getByRole("region", {
      name: "Delete organization",
    });
    expect(
      within(closing).getByRole("button", { name: "Delete organization" }),
    ).toBeInTheDocument();
    expect(container.textContent).not.toContain("grn:");
  });

  it("leads an owner to the company's data", async () => {
    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(
      screen.getByRole("link", { name: "Open company data" }),
    ).toHaveAttribute("href", "/console/orgs/acme/settings/data");
  });

  it.each([
    ["who is no owner", () => refused(403)],
    [
      "an owner where garam keeps no files",
      () =>
        problem(409, "failed_precondition", "none", {
          reason: "org_export_unconfigured",
        }),
    ],
  ])("says nothing of the company's data to %s", async (_, answer) => {
    server.use(http.get(`${ORG}/exports`, answer));

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(screen.getByText("garam.sh/acme")).toBeInTheDocument();
    expect(screen.queryByText("Company data")).toBeNull();
  });

  it("leads an owner to what garam's staff may read, where it is offered", async () => {
    server.use(
      http.get(`${ORG}/staff-grants`, () => HttpResponse.json({ grants: [] })),
    );
    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(
      screen.getByRole("link", { name: "Open garam staff access" }),
    ).toHaveAttribute("href", "/console/orgs/acme/settings/staff");
  });

  it.each([
    ["who is no owner", () => refused(403)],
    ["an owner where it is not offered", () => problem(404, "not_found", "no")],
    ["an owner garam did not answer", () => HttpResponse.error()],
  ])("says nothing of garam's staff to %s", async (_, answer) => {
    server.use(http.get(`${ORG}/staff-grants`, answer));

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(screen.getByText("garam.sh/acme")).toBeInTheDocument();
    expect(screen.queryByText(/staff/i)).toBeNull();
  });

  it("copies the address", async () => {
    const user = userEvent.setup();
    await renderServerComponent(OrgSettingsPage(params("acme")));

    await user.click(screen.getByRole("button", { name: "Copy" }));

    expect(await navigator.clipboard.readText()).toBe("garam.sh/acme");
  });

  it("sends only the name", async () => {
    const sent = recordChanges();

    await rename("  Acme Corp ");

    await vi.waitFor(() => expect(sent).toEqual([{ name: "Acme Corp" }]));
    await vi.waitFor(() =>
      expect(screen.queryByRole("textbox", { name: "Name" })).toBeNull(),
    );
  });

  it("says a refused rename in its row and keeps what was typed", async () => {
    server.use(
      http.patch(ORG, () => problem(403, "permission_denied", "org: denied")),
    );

    const { field } = await rename("Acme Corp");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      REFUSAL_COPY.permissionDenied,
    );
    expect(field).toHaveValue("Acme Corp");
    expect(screen.queryByText("org: denied")).toBeNull();
  });

  it("offers no Save for an empty name", async () => {
    const user = userEvent.setup();
    await renderServerComponent(OrgSettingsPage(params("acme")));
    await user.click(screen.getByRole("button", { name: "Change" }));

    await user.clear(screen.getByRole("textbox", { name: "Name" }));

    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("saves the errands switch as it is pressed", async () => {
    server.use(
      http.get(ORG, () => HttpResponse.json({ ...acme, errands: false })),
    );
    const sent = recordChanges();
    const user = userEvent.setup();
    await renderServerComponent(OrgSettingsPage(params("acme")));

    await user.click(
      screen.getByRole("switch", { name: "Give my bot organization tasks" }),
    );

    await vi.waitFor(() => expect(sent).toEqual([{ errands: true }]));
  });

  it("puts the errands switch back and says why when the save is refused", async () => {
    server.use(
      http.get(ORG, () => HttpResponse.json({ ...acme, errands: false })),
      http.patch(ORG, () => refused(403)),
    );
    const user = userEvent.setup();
    await renderServerComponent(OrgSettingsPage(params("acme")));
    const errands = screen.getByRole("switch", {
      name: "Give my bot organization tasks",
    });

    await user.click(errands);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      REFUSAL_COPY.permissionDenied,
    );
    expect(errands).toHaveAttribute("aria-checked", "false");
  });

  it("draws no errands switch where garam says nothing about errands", async () => {
    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(screen.queryByRole("switch")).toBeNull();
  });

  it("asks the server about renaming and deleting in one check", async () => {
    const asked: string[][] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/permission-checks`,
        async ({ request }) => {
          const { checks } = (await request.json()) as {
            checks: { action: string }[];
          };
          asked.push(checks.map((check) => check.action));
          return HttpResponse.json({
            results: checks.map((check) => ({ ...check, decision: "allow" })),
          });
        },
      ),
    );

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(asked).toEqual([["iam:org.edit", "iam:org.delete"]]);
  });

  it.each(["allow", "unknown"] as const)(
    "offers both controls when the check answers %s",
    async (decision) => {
      server.use(answerPermissionChecks(() => decision));

      await renderServerComponent(OrgSettingsPage(params("acme")));

      expect(changeName()).toBeInTheDocument();
      expect(deleteButton()).toBeInTheDocument();
    },
  );

  it("leaves the rename out when only the rename is denied, and keeps the name readable", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:org.edit" ? "deny" : "allow",
      ),
    );

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(changeName()).toBeNull();
    expect(screen.getByText("Acme")).toBeInTheDocument();
    // The control: the delete, which the server allowed, is still
    // offered.
    expect(deleteButton()).toBeInTheDocument();
  });

  it("leaves deleting out when only the delete is denied", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:org.delete" ? "deny" : "allow",
      ),
    );

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(
      screen.queryByRole("region", { name: "Delete organization" }),
    ).toBeNull();
    expect(deleteButton()).toBeNull();
    // The control: the rename, which the server allowed, is still
    // offered.
    expect(changeName()).toBeInTheDocument();
  });

  it("keeps the delete control when only the preview is refused", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/deletion-preview`, () => refused(403)),
    );

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(
      screen.getByRole("button", { name: "Delete organization" }),
    ).toBeInTheDocument();
  });

  it.each([403, 404])(
    "renders not-found when the organization read answers %i",
    async (status) => {
      server.use(http.get(`${API_URL}/v1/orgs/acme`, () => refused(status)));

      await expect(
        renderServerComponent(OrgSettingsPage(params("acme"))),
      ).rejects.toThrow("NEXT_NOT_FOUND");
    },
  );

  it("says the API is unreachable rather than offering a form", async () => {
    server.use(http.get(`${API_URL}/*`, () => HttpResponse.error()));

    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(screen.getByText("Cannot reach the API")).toBeInTheDocument();
    expect(changeName()).toBeNull();
    expect(deleteButton()).toBeNull();
  });

  it("sends a rejected session to the login page", async () => {
    server.use(...signedOut());

    await expect(
      renderServerComponent(OrgSettingsPage(params("acme"))),
    ).rejects.toThrow("NEXT_REDIRECT:/auth/sign-in");
  });
});

describe("where the organization's bots can go", () => {
  function serveReach(botInternet: "open" | "listed", botHosts: string[]) {
    const sent: unknown[] = [];
    const organization = { ...acme, botInternet, botHosts };
    server.use(
      http.get(ORG, () => HttpResponse.json(organization)),
      http.patch(ORG, async ({ request }) => {
        const body = (await request.json()) as object;
        sent.push(body);
        return HttpResponse.json({ ...organization, ...body });
      }),
    );
    return sent;
  }

  const region = () => screen.queryByRole("region", { name: REACH });
  const REACH = "Where bots can go";

  async function open() {
    await renderServerComponent(OrgSettingsPage(params("acme")));
    return within(screen.getByRole("region", { name: REACH }));
  }

  it("is left out of a garam that has no such setting", async () => {
    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(region()).toBeNull();
  });

  it("is left out for who may not change the organization", async () => {
    serveReach("open", []);
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:org.edit" ? "deny" : "allow",
      ),
    );
    await renderServerComponent(OrgSettingsPage(params("acme")));

    expect(region()).toBeNull();
  });

  it("saves the typed list only when pressed", async () => {
    const sent = serveReach("open", []);
    const user = userEvent.setup();
    const section = await open();

    await user.click(
      section.getByRole("radio", { name: "Listed addresses only" }),
    );
    await user.type(
      section.getByRole("textbox", { name: "Addresses" }),
      "GitHub.com{Enter}registry.npmjs.org{Enter}github.com",
    );
    expect(sent).toEqual([]);
    await user.click(section.getByRole("button", { name: "Save" }));

    await vi.waitFor(() =>
      expect(sent).toEqual([
        {
          botInternet: "listed",
          botHosts: ["github.com", "registry.npmjs.org"],
        },
      ]),
    );
  });

  it("names what is not a domain name and does not save", async () => {
    const sent = serveReach("listed", ["github.com"]);
    const user = userEvent.setup();
    const section = await open();

    await user.type(
      section.getByRole("textbox", { name: "Addresses" }),
      "{Enter}https://example.com",
    );

    expect(section.getByRole("alert")).toHaveTextContent("https://example.com");
    expect(section.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(sent).toEqual([]);
  });

  it("opens the internet again and leaves the list kept", async () => {
    const sent = serveReach("listed", ["github.com"]);
    const user = userEvent.setup();
    const section = await open();

    await user.click(
      section.getByRole("radio", { name: "The whole internet" }),
    );
    await user.click(section.getByRole("button", { name: "Save" }));

    await vi.waitFor(() => expect(sent).toEqual([{ botInternet: "open" }]));
  });
});
