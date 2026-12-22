import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import CoworkTrash from "@/app/console/orgs/[org]/cowork/trash/page";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { answerCowork as answer, coworkPage } from "@/testing/mocks/cowork";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const PLAN = coworkPage({ id: "p-plan", title: "Plan" });
const NOTES = coworkPage({
  id: "p-notes",
  title: "Notes",
  parent: "p-plan",
  trashedAt: "2026-12-21T09:00:00Z",
});
const BOARD = coworkPage({
  id: "p-board",
  title: "Board",
  kind: "canvas",
  trashedAt: "2026-12-20T09:00:00Z",
});
const LEARNED = coworkPage({
  id: "p-learned",
  title: "Learned",
  parent: "p-memory",
  trashedAt: "2026-12-19T09:00:00Z",
});
const MEMORY = coworkPage({
  id: "p-memory",
  title: ".memory",
  reserved: "memory",
});

/** Opens the trash holding the pages given. */
async function open(trashed = [NOTES, BOARD]) {
  answer([PLAN]);
  server.use(
    http.get(`${BASE}/pages`, ({ request }) =>
      HttpResponse.json({
        pages:
          new URL(request.url).searchParams.get("trashed") === "true"
            ? trashed
            : [PLAN],
      }),
    ),
    http.get(`${BASE}/pages/p-memory`, () => HttpResponse.json(MEMORY)),
  );
  await render();
}

async function render() {
  const page = await CoworkTrash({
    params: Promise.resolve({ org: "acme" }),
  });
  await renderServerComponent(
    Promise.resolve(<LocaleProvider locale="en">{page}</LocaleProvider>),
  );
}

const row = (name: string) =>
  screen.getByRole("row", { name: new RegExp(`^${name}`) });

/** Confirms the act of one row in its dialog. */
async function act(name: string, label: string) {
  const user = userEvent.setup();
  await user.click(within(row(name)).getByRole("button", { name: label }));
  const dialog = await screen.findByRole("alertdialog");
  await user.click(within(dialog).getByRole("button", { name: label }));
}

describe("the Cowork trash", () => {
  it("lists each page with its kind and where it was trashed from", async () => {
    await open([NOTES, BOARD, LEARNED]);

    expect(row("Notes")).toHaveTextContent(/Page.*Plan/);
    expect(row("Board")).toHaveTextContent(/Canvas.*the top/);
    // The tree leaves out the bots' memory.
    expect(row("Learned")).toHaveTextContent(".memory");
  });

  it("restores a page once confirmed", async () => {
    const sent: string[] = [];
    await open();
    server.use(
      http.post(`${BASE}/pages/:id/restore`, ({ params }) => {
        sent.push(String(params.id));
        return HttpResponse.json(PLAN);
      }),
    );

    await act("Notes", "Restore");

    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(sent).toEqual(["p-notes"]);
  });

  it("deletes a page for good only once confirmed", async () => {
    const sent: string[] = [];
    await open();
    server.use(
      http.post(`${BASE}/nodes/:id/purge`, ({ params }) => {
        sent.push(String(params.id));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();

    await user.click(
      within(row("Board")).getByRole("button", { name: "Delete for good" }),
    );
    expect(await screen.findByRole("alertdialog")).toHaveTextContent(
      "cannot be undone",
    );
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(sent).toEqual([]);

    await act("Board", "Delete for good");

    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(sent).toEqual(["p-board"]);
  });

  it("keeps the dialog open over a delete the platform refuses", async () => {
    await open();
    server.use(
      http.post(`${BASE}/nodes/:id/purge`, () =>
        problem(403, "permission_denied", "Only its author deletes it."),
      ),
    );

    await act("Board", "Delete for good");

    const dialog = screen.getByRole("alertdialog");
    expect(await within(dialog).findByRole("alert")).toBeInTheDocument();
  });

  it("offers no act to a caller who may not write", async () => {
    answer([PLAN]);
    server.use(
      http.get(`${BASE}/pages`, () => HttpResponse.json({ pages: [BOARD] })),
      answerPermissionChecks(() => "deny"),
    );
    await render();

    expect(row("Board")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says an empty trash is empty", async () => {
    await open([]);

    expect(screen.getByText("Trash is empty")).toBeInTheDocument();
  });
});
