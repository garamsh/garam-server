import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ActionDialog } from "@/app/console/_components/action-dialog";
import {
  CommandPalette,
  openCoworkPalette,
} from "@/app/console/_components/command-palette";
import { ReportShellCowork } from "@/app/console/_components/cowork/report";
import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";
import { API_URL, COWORK_PLAN_ID } from "@/testing/mocks/handlers";
import { coworkPage } from "@/testing/mocks/cowork";
import { server } from "@/testing/setup";
import { stubLocalStorage } from "@garam/design/testing/storage";

const route = vi.hoisted(() => ({
  pathname: "/console/orgs/acme",
  push: vi.fn(),
  dialogLoaded: false,
}));

vi.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => route.pathname,
  useRouter: () => ({ push: route.push }),
}));

// Records when the dialog's module is first imported, which is what
// shipping it apart from the page means.
vi.mock("@/app/console/_components/command-palette-dialog", async (load) => {
  route.dialogLoaded = true;
  return await load();
});

// cmdk measures its list with ResizeObserver, which jsdom lacks.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const orgs = [
  { slug: "acme", name: "Acme" },
  { slug: "globex", name: "Globex" },
];

beforeEach(() => {
  route.push.mockClear();
  route.pathname = "/console/orgs/acme";
  stubLocalStorage();
});

function renderPalette(
  list: typeof orgs | null = orgs,
  locale: "en" | "ko" = "en",
) {
  return render(
    <LocaleProvider locale={locale}>
      <input aria-label="Team name" />
      <CommandPalette orgs={list} />
    </LocaleProvider>,
  );
}

function renderPaletteAs(role: "owner" | "member", hidden: string[] = []) {
  return render(
    <>
      <ReportOrgShell
        org="acme"
        name={null}
        user={null}
        role={role}
        hidden={hidden}
      />
      <CommandPalette orgs={orgs} />
    </>,
  );
}

const listed = (name: string) =>
  within(screen.getByRole("group", { name }))
    .getAllByRole("option")
    .map((option) => option.textContent);

const goTo = () => listed("Go to");

async function openPalette(user: ReturnType<typeof userEvent.setup>) {
  await user.keyboard("{Control>}k{/Control}");
  return screen.findByRole("dialog", { name: "Search or jump to" });
}

describe("command palette", () => {
  it("puts nothing on the page while closed", () => {
    renderPalette();

    expect(screen.queryByRole("button", { name: /Search/ })).toBeNull();
    expect(screen.queryByRole("heading")).not.toBeInTheDocument();
  });

  it("loads the dialog's code only once it is opened", async () => {
    const user = userEvent.setup();
    renderPalette();
    expect(route.dialogLoaded).toBe(false);

    await openPalette(user);

    expect(route.dialogLoaded).toBe(true);
  });

  it("looks through Cowork's pages alone when Cowork asks", async () => {
    route.pathname = "/console/orgs/acme/cowork";
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[coworkPage({ id: "p-plan", title: "Plan" })]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CommandPalette orgs={orgs} />
      </LocaleProvider>,
    );

    act(() => openCoworkPalette());
    await screen.findByRole("dialog", { name: "Find in Cowork" });

    expect(screen.getAllByRole("option").map((one) => one.textContent)).toEqual(
      ["Plan"],
    );
  });

  it("lists the caller's schedules and to-dos by the group's name", async () => {
    const entry = (
      id: string,
      title: string,
      properties: Record<string, unknown>,
    ) => ({
      page: coworkPage({ id, title, properties }),
      roles: ["assignee"],
    });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/agenda/scheduled`, () =>
        HttpResponse.json({
          entries: [
            entry("p-past", "Last week", {
              when: { start: "2000-01-01T09:00:00Z" },
            }),
            entry("p-next", "Weekly sync", {
              when: { start: "2999-01-01T09:00:00Z" },
            }),
          ],
        }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/cowork/agenda/assigned`, () =>
        HttpResponse.json({
          entries: [
            entry("p-todo", "Read the draft", {
              due: { start: "2026-12-24" },
            }),
          ],
        }),
      ),
    );
    const user = userEvent.setup();
    renderPalette();
    await openPalette(user);

    await user.keyboard("my to");
    expect(
      await screen.findByRole("option", { name: /Read the draft\s*Dec 24/ }),
    ).toBeInTheDocument();
    await user.keyboard("{Control>}a{/Control}my sch");
    expect(
      await screen.findByRole("option", { name: /Weekly sync/ }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /Last week/ })).toBeNull();
    await user.click(screen.getByRole("option", { name: /Weekly sync/ }));

    expect(route.push).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-next");
  });

  it("opens on ⌘K and on Ctrl+K", async () => {
    const user = userEvent.setup();
    renderPalette();

    await user.keyboard("{Meta>}k{/Meta}");
    expect(
      await screen.findByRole("dialog", { name: "Search or jump to" }),
    ).toBeInTheDocument();

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.keyboard("{Control>}k{/Control}");
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  it("opens on / except while text is being typed", async () => {
    const user = userEvent.setup();
    renderPalette();

    await user.click(screen.getByRole("textbox", { name: "Team name" }));
    await user.keyboard("/");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Team name" })).toHaveValue("/");

    // Control: the same key away from a field opens it.
    await user.click(document.body);
    await user.keyboard("/");
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  for (const [key, keys] of [
    ["/", "/"],
    ["Ctrl+K", "{Control>}k{/Control}"],
  ] as const) {
    it(`does not open on ${key} over an alert dialog`, async () => {
      const user = userEvent.setup();
      // Loaded up front, so a dialog that wrongly opened would be on
      // screen within the wait below rather than still loading.
      await import("@/app/console/_components/command-palette-dialog");
      const { rerender } = render(
        <>
          <div role="alertdialog" aria-label="Save the operator key" />
          <CommandPalette orgs={orgs} />
        </>,
      );

      await user.keyboard(keys);
      await expect(
        screen.findByRole("dialog", undefined, { timeout: 300 }),
      ).rejects.toThrow();

      // Control: the same key opens it once the alert dialog is gone.
      rerender(<CommandPalette orgs={orgs} />);
      await user.keyboard(keys);
      expect(
        await screen.findByRole("dialog", { name: "Search or jump to" }),
      ).toBeInTheDocument();
    });
  }

  it("jumps to a section of the organization on screen", async () => {
    const user = userEvent.setup();
    renderPaletteAs("owner");

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "access log");
    await user.keyboard("{Enter}");

    expect(route.push).toHaveBeenCalledWith("/console/orgs/acme/audit");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("goes where an administrator's menu goes, by its names", async () => {
    const user = userEvent.setup();
    renderPaletteAs("owner");

    await openPalette(user);
    expect(goTo()).toEqual([
      "Chat",
      "Inbox",
      "My bots",
      "My documents",
      "Skills",
      "Teams",
      "Cowork",
      "Trash",
    ]);
    // The organization's screens, by the names and in the order of the
    // garam console's menu.
    expect(listed("garam console")).toEqual([
      "Members",
      "Permissions",
      "Access log",
      "Connectors",
      "Skills",
      "Products",
      "General",
    ]);

    await user.click(screen.getByRole("option", { name: "My bots" }));
    expect(route.push).toHaveBeenCalledWith("/console/bots");
  });

  it("offers a member no list their menu does not draw", async () => {
    const user = userEvent.setup();
    renderPaletteAs("member");

    await openPalette(user);
    expect(goTo()).toEqual([
      "Chat",
      "Inbox",
      "My bots",
      "My documents",
      "Skills",
      "Teams",
      "Cowork",
      "Products",
      "Trash",
    ]);
    expect(screen.queryByRole("group", { name: "garam console" })).toBeNull();
  });

  it("finds a section by its address as well as its name", async () => {
    const user = userEvent.setup();
    renderPaletteAs("owner");

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "audit");
    expect(screen.getByRole("option", { name: "Access log" })).toBeVisible();
  });

  it("finds a section by what a person does there", async () => {
    const user = userEvent.setup();
    renderPaletteAs("owner");

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "invite");
    expect(screen.getByRole("option", { name: "Members" })).toBeVisible();

    await user.clear(screen.getByRole("combobox"));
    await user.type(screen.getByRole("combobox"), "polic");
    expect(screen.getByRole("option", { name: "Permissions" })).toBeVisible();

    await user.clear(screen.getByRole("combobox"));
    await user.type(screen.getByRole("combobox"), "kubernetes");
    expect(screen.getByRole("option", { name: "Connectors" })).toBeVisible();
  });

  it("matches what was typed as written, not scattered letters", async () => {
    const user = userEvent.setup();
    renderPaletteAs("owner");

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "ccess");
    expect(screen.getByRole("option", { name: "Access log" })).toBeVisible();

    await user.clear(screen.getByRole("combobox"));
    await user.type(screen.getByRole("combobox"), "ac lg");
    expect(
      screen.queryByRole("option", { name: "Access log" }),
    ).not.toBeInTheDocument();
    // The organization's objects are searched too, so the answer waits
    // on that search.
    expect(
      await screen.findByText("Nothing matches that."),
    ).toBeInTheDocument();
  });

  it("says which keys open, move and close", async () => {
    const user = userEvent.setup();
    renderPalette();

    const dialog = await openPalette(user);

    // Presence: each hint is a key and the word after it.
    expect(dialog).toHaveTextContent(/↵\s*to open/);
    expect(dialog).toHaveTextContent(/esc\s*to close/);
  });

  it("words itself in Korean for a Korean console", async () => {
    const user = userEvent.setup();
    renderPalette(orgs, "ko");

    await user.keyboard("{Control>}k{/Control}");
    const dialog = await screen.findByRole("dialog", {
      name: "검색 또는 이동",
    });

    expect(dialog).toHaveTextContent("이동");
    expect(dialog).toHaveTextContent("구성원");
    expect(dialog).toHaveTextContent("새 조직");
    expect(dialog).toHaveTextContent("시스템 테마 사용");
    expect(dialog).toHaveTextContent(/↵\s*열기/);
    expect(dialog).not.toHaveTextContent("Go to");
    expect(
      screen.getByPlaceholderText("구성원, 봇, 팀, Cowork 항목 찾기…"),
    ).toBeVisible();
  });

  it("opens the Cowork's trash", async () => {
    const user = userEvent.setup();
    renderPalette();
    await openPalette(user);

    await user.click(screen.getByRole("option", { name: "Trash" }));

    expect(route.push).toHaveBeenCalledWith("/console/orgs/acme/cowork/trash");
  });

  it("switches organization", async () => {
    const user = userEvent.setup();
    renderPalette();

    await openPalette(user);
    await user.click(screen.getByRole("option", { name: "Globex" }));

    expect(route.push).toHaveBeenCalledWith("/console/orgs/globex");
  });

  it("offers no sections outside an organization", async () => {
    const user = userEvent.setup();
    route.pathname = "/console/orgs";
    renderPalette();

    await openPalette(user);

    expect(
      screen.queryByRole("option", { name: "Teams" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Acme" })).toBeInTheDocument();
  });

  it("offers no sections for an organization the caller does not hold", async () => {
    const user = userEvent.setup();
    route.pathname = "/console/orgs/initech";
    renderPalette();

    await openPalette(user);

    expect(
      screen.queryByRole("option", { name: "Teams" }),
    ).not.toBeInTheDocument();
  });

  it("changes the theme", async () => {
    const user = userEvent.setup();
    renderPalette();

    await openPalette(user);
    await user.click(screen.getByRole("option", { name: "Use dark theme" }));

    expect(document.documentElement).toHaveClass("dark");
  });

  it("searches the organization's objects once something is typed, and reads none before", async () => {
    const asked: string[] = [];
    server.events.on("request:start", ({ request }) => {
      asked.push(new URL(request.url).pathname);
    });
    const user = userEvent.setup();
    renderPalette();

    await openPalette(user);
    // Past the 200 ms the palette lets typing rest before it asks, so
    // a search it ran without anything typed would have been sent.
    await act(() => new Promise((resolve) => setTimeout(resolve, 400)));
    // Found, not browsed: nothing typed reads and lists no object.
    expect(asked).toEqual([]);
    expect(
      screen.queryByRole("option", { name: /1c3d5e7f90a2b4c6/ }),
    ).not.toBeInTheDocument();

    // An agent with no name is found and shown by its identifier.
    await user.type(screen.getByRole("combobox"), "1c3d");
    // Presence: the option's name goes on to carry the identifier.
    expect(
      await screen.findByRole("option", { name: /1c3d5e7f90a2b4c6/ }),
    ).toBeVisible();
    expect(
      screen.queryByRole("option", { name: /Engineering/ }),
    ).not.toBeInTheDocument();
    await user.keyboard("{Enter}");

    expect(route.push).toHaveBeenCalledWith(
      "/console/orgs/acme/agents/1c3d5e7f90a2b4c6",
    );
  });

  it("finds a Cowork page by its body and opens it", async () => {
    const user = userEvent.setup();
    renderPalette();

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "rollout");

    const page = await screen.findByRole("option", { name: /^Launch plan/ });
    expect(page).toHaveTextContent("Page");
    await user.click(page);

    expect(route.push).toHaveBeenCalledWith(
      `/console/orgs/acme/cowork/${COWORK_PLAN_ID}`,
    );
  });

  it("shows an agent by the name the search answers with (ADR-0119)", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/search`, () =>
        HttpResponse.json({
          found: [
            {
              kind: "bot",
              objects: [
                {
                  grn: "grn:acme/iam/bot/1c3d5e7f90a2b4c6",
                  name: "Watson",
                },
              ],
              more: 0,
            },
          ],
        }),
      ),
    );
    const user = userEvent.setup();
    renderPalette();

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "wats");

    // Presence: the option's name goes on to carry the identifier.
    expect(
      await screen.findByRole("option", { name: /^Watson/ }),
    ).toBeVisible();
  });

  it("answers a few of each kind and links the list for the rest", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/search`, () =>
        HttpResponse.json({
          found: [
            {
              kind: "person",
              objects: Array.from({ length: 5 }, (_, index) => ({
                grn: `grn:root/iam/user/sam-${index}`,
                name: `Sam ${index}`,
              })),
              more: 2,
            },
          ],
        }),
      ),
    );
    const user = userEvent.setup();
    renderPalette();

    await openPalette(user);
    await user.type(screen.getByRole("combobox"), "sam");

    await screen.findByRole("option", { name: /^Sam 0/ });
    expect(screen.getAllByRole("option", { name: /^Sam \d/ })).toHaveLength(5);
    await user.click(
      screen.getByRole("option", { name: "2 more in members…" }),
    );

    expect(route.push).toHaveBeenCalledWith("/console/orgs/acme/people");
  });

  it("offers no section the server denies the caller", async () => {
    const user = userEvent.setup();
    renderPaletteAs("owner", ["permissions"]);

    await openPalette(user);

    expect(
      screen.queryByRole("option", { name: "Permissions" }),
    ).not.toBeInTheDocument();
    // Control: a section the server allows is still offered.
    expect(screen.getByRole("option", { name: "Teams" })).toBeInTheDocument();
  });

  it("opens on . with the page's actions alone, each with its consequence", async () => {
    const user = userEvent.setup();
    const action = vi.fn(async () => ({ status: "idle" }));
    render(
      <>
        <input aria-label="Team name" />
        <ActionDialog
          trigger={<Button type="button">Delete group</Button>}
          title="Delete Engineering?"
          description={<p>This removes the team.</p>}
          action={action}
          initialState={{ status: "idle" }}
          fields={{}}
          confirmLabel="Delete team"
          pendingLabel="Deleting…"
          done={() => false}
          command={{
            label: "Delete team",
            consequence: "Removes the team and its memberships.",
          }}
        />
        <CommandPalette orgs={orgs} />
      </>,
    );

    await user.click(screen.getByRole("textbox", { name: "Team name" }));
    await user.keyboard(".");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    // Control: the same key away from a field opens it.
    await user.click(document.body);
    await user.keyboard(".");
    const palette = await screen.findByRole("dialog", {
      name: "Actions on this page",
    });
    expect(palette).toHaveTextContent("Removes the team and its memberships.");
    expect(
      screen.queryByRole("option", { name: "Use dark theme" }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("option", { name: /^Delete team/ }));

    expect(
      await screen.findByRole("alertdialog", { name: "Delete Engineering?" }),
    ).toBeInTheDocument();
    expect(action).not.toHaveBeenCalled();
  });

  it("says when the page offers no actions", async () => {
    const user = userEvent.setup();
    renderPalette();

    await user.keyboard(".");

    expect(
      await screen.findByText("This page offers no actions here."),
    ).toBeInTheDocument();
  });
});
