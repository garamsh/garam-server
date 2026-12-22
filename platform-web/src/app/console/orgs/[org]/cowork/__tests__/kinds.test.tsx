import { screen, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { dropPorts } from "@/app/console/_components/cowork/ports";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/p-one",
}));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;

type Kind = "page" | "chat_room" | "file" | "canvas";

const PAGES = {
  page: coworkPage({ id: "p-one", title: "Plan", body: "Ship it on Monday" }),
  chat_room: coworkPage({ id: "p-one", title: "Room", kind: "chat_room" }),
  file: coworkPage({
    id: "p-one",
    title: "Sheet",
    kind: "file",
    file: { mediaType: "application/pdf", bytes: 3 },
  }),
  canvas: coworkPage({
    id: "p-one",
    title: "Board",
    kind: "canvas",
    body: "not a canvas",
  }),
};

/** What of each kind shows that its content is on screen. */
const content = {
  page: () => screen.findByText("Ship it on Monday"),
  chat_room: () => screen.findByText("See you at noon"),
  file: () => screen.findByRole("link", { name: en["cowork.download"] }),
  canvas: () => screen.findByText(en["cowork.canvas.unreadable"]),
};

/** The server's reads of one page: it shares a page and no other kind. */
function answer(kind: Kind) {
  answerCowork([PAGES[kind]]);
  server.use(
    http.get(`${BASE}/nodes/:id/sharing`, () =>
      kind === "page"
        ? HttpResponse.json({ shares: [], recipients: [], listedOnly: false })
        : problem(400, "invalid_argument", "not shareable"),
    ),
    http.get(`${BASE}/nodes/:id/room/messages`, ({ request }) =>
      new URL(request.url).searchParams.has("pageToken")
        ? HttpResponse.json({
            messages: [
              {
                id: "m-1",
                sender: "grn:root/iam/user/alice",
                body: "Anyone there?",
                sentAt: "2026-01-02T03:00:00Z",
              },
            ],
          })
        : HttpResponse.json({
            messages: [
              {
                id: "m-2",
                sender: "grn:root/iam/user/gone",
                body: "See you at noon",
                sentAt: "2026-01-02T03:04:00Z",
              },
            ],
            nextPageToken: "older",
          }),
    ),
  );
}

async function open() {
  await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-one" }),
      searchParams: Promise.resolve({}),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
}

const shareButton = () =>
  screen.queryByRole("button", { name: /^(Share|Everyone|\d+ people)/ });

/** The control the screen hides where the page is not shared. */
const beforeMore = () =>
  document.querySelector("[data-page-more]")!.previousElementSibling;

const HIDES = "has(+[data-page-more])";

afterEach(() => dropPorts());

describe("opening a page of each kind", () => {
  it.each(["page", "chat_room", "file", "canvas"] as const)(
    "shows what a %s holds",
    async (kind) => {
      answer(kind);

      await open();

      expect(await content[kind]()).toBeVisible();
    },
  );

  it("offers Share on a page", async () => {
    answer("page");

    await open();

    expect(shareButton()).toBe(beforeMore());
    expect(document.querySelector("[data-fill]")!.className).not.toContain(
      HIDES,
    );
  });

  // The header is the shared screens' own, so Share is hidden by a rule
  // on the control before the ⋯, which a test sees as the rule and what
  // it matches.
  it.each(["chat_room", "file", "canvas"] as const)(
    "hides Share on a %s",
    async (kind) => {
      answer(kind);

      await open();

      expect(document.querySelector("[data-fill]")!.className).toContain(HIDES);
      expect(shareButton()).toBe(beforeMore());
    },
  );

  it("reads a room's messages oldest first, across the server's pages", async () => {
    answer("chat_room");

    await open();

    const said = await screen.findByRole("list", {
      name: en["cowork.room.messages"],
    });
    const lines = [...said.querySelectorAll(":scope > li")].map(
      (li) => li.textContent,
    );
    expect(lines).toHaveLength(2);
    expect(lines[0]).toContain("Anyone there?");
    expect(lines[1]).toContain(en["cowork.room.someone"]);
  });

  it("opens a room whose messages cannot be read, and says so", async () => {
    answer("chat_room");
    server.use(
      http.get(`${BASE}/nodes/:id/room/messages`, () =>
        problem(400, "invalid_argument", "no"),
      ),
    );

    await open();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      en["cowork.room.unread"],
    );
  });
});

describe("a read beside the page that fails", () => {
  it.each([
    ["sharing", `${BASE}/nodes/:id/sharing`],
    ["comments", `${BASE}/nodes/:id/comments`],
    ["backlinks", `${BASE}/pages/:id/backlinks`],
    ["pins", `${BASE}/pinned-pages`],
    ["members", `${API_URL}/v1/orgs/acme/members`],
    ["teams", `${API_URL}/v1/orgs/acme/groups`],
  ])("leaves the body readable without the %s", async (_, address) => {
    answer("page");
    let asked = 0;
    server.use(
      http.get(address, () => {
        asked += 1;
        return problem(400, "invalid_argument", "no");
      }),
    );

    await open();

    expect(await content.page()).toBeVisible();
    await waitFor(() => expect(asked).toBeGreaterThan(0));
  });

  it("still answers a missing page where a read beside it is a 404", async () => {
    answer("page");
    server.use(
      http.get(`${BASE}/pages/:id/backlinks`, () =>
        problem(404, "not_found", "no"),
      ),
    );

    await expect(open()).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
