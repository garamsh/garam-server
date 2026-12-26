import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import CoworkFiles from "@/app/console/orgs/[org]/cowork/files/page";
import { coworkRead } from "@/features/orgs";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/cowork/files",
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));
// The browser's read is a GET of the web's own route; here it goes
// straight to the read that route runs.
vi.mock("@/features/orgs/actions", async (load) => {
  const { coworkRead } = await import("@/features/orgs");
  return {
    ...(await load<object>()),
    listFilePages: async (...given: [string, string]) => {
      const found = coworkRead("listFilePages", given);
      return "read" in found ? await found.read : undefined;
    },
  };
});

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const SHEET = coworkPage({
  id: "p-sheet",
  title: "Budget",
  parentTitle: "Plans",
  changedAt: "2026-12-20T09:00:00Z",
});
const PHOTO = coworkPage({
  id: "p-photo",
  title: "Photo",
  changedAt: "2026-12-19T09:00:00Z",
});

/** Opens the files, the server answering one answer to each token. */
async function open(answers: Record<string, object>) {
  const asked: string[] = [];
  server.use(
    http.get(`${BASE}/pages`, ({ request }) => {
      const query = new URL(request.url).searchParams;
      if (query.get("files") !== "true")
        return problem(400, "invalid_argument", "not the files");
      const token = query.get("pageToken") ?? "";
      asked.push(token);
      return HttpResponse.json(answers[token]);
    }),
  );
  const page = await CoworkFiles({
    params: Promise.resolve({ org: "acme" }),
  });
  await renderServerComponent(
    Promise.resolve(<LocaleProvider locale="en">{page}</LocaleProvider>),
  );
  return asked;
}

const titles = () =>
  screen.getAllByRole("link").map((link) => link.textContent);

describe("the Cowork files", () => {
  it("lists each file with where it lies, and opens its page", async () => {
    await open({ "": { pages: [SHEET, PHOTO] } });

    expect(screen.getByRole("heading", { name: "Files" })).toBeVisible();
    const [sheet] = screen.getAllByRole("link");
    expect(sheet).toHaveTextContent(/Budget.*Plans/);
    expect(sheet).toHaveAttribute("href", "/console/orgs/acme/cowork/p-sheet");
    expect(screen.queryByRole("button", { name: "More" })).toBeNull();
  });

  it("says there are none only when all was read", async () => {
    await open({ "": { pages: [] } });

    expect(screen.getByText("No files yet")).toBeVisible();
  });

  it("reads on where asked, past an answer that holds none", async () => {
    const asked = await open({
      "": { pages: [], nextPageToken: "t1" },
      t1: { pages: [SHEET], nextPageToken: "t2" },
      t2: { pages: [SHEET, PHOTO] },
    });
    const user = userEvent.setup();

    expect(screen.queryByText("No files yet")).toBeNull();
    expect(asked).toEqual([""]);
    await user.click(screen.getByRole("button", { name: "More" }));
    await screen.findByRole("link", { name: /Budget/ });
    await user.click(screen.getByRole("button", { name: "More" }));
    await screen.findByRole("link", { name: /Photo/ });

    expect(asked).toEqual(["", "t1", "t2"]);
    expect(titles()).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "More" })).toBeNull();
  });

  it("is a read the browser may ask for by name", () => {
    server.use(
      http.get(`${BASE}/pages`, () => HttpResponse.json({ pages: [] })),
    );

    expect(coworkRead("listFilePages", ["acme", "t1"])).toHaveProperty("read");
    expect(coworkRead("listFilePages", ["..", "t1"])).toEqual({
      refused: "arguments",
    });
  });

  it("says a read the server refused", async () => {
    server.use(
      http.get(`${BASE}/pages`, () => problem(403, "permission_denied", "no")),
    );
    const page = await CoworkFiles({
      params: Promise.resolve({ org: "acme" }),
    });
    await renderServerComponent(
      Promise.resolve(<LocaleProvider locale="en">{page}</LocaleProvider>),
    );

    expect(screen.queryByText("No files yet")).toBeNull();
  });
});
