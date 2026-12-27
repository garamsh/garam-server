import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { conversationHref } from "@/app/console/_components/cowork/links";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import SharedPage from "@/app/console/shared/[share]/page";
import { en } from "@/lib/messages/en";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
const moved = vi.hoisted(() => ({ pushed: [] as string[], refreshed: 0 }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({
    refresh: () => moved.refreshed++,
    push: (url: string) => moved.pushed.push(url),
  }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

const ALL = en["cowork.comment.all"];
const WRITE = en["cowork.comment.write"];
const SEND = en["cowork.comment.send"];
// The bubble says how many are open before what it opens.
const BUBBLE = new RegExp(`${ALL}$`);
const NODE = `${API_URL}/v1/orgs/acme/cowork/nodes/p-plan/comments`;
const SHARE = `${API_URL}/v1/me/cowork/shared/s-copy`;

const said = (id: string, body: string) => ({
  id,
  author: "grn:root/iam/user/bob",
  name: "Bob",
  bot: false,
  body,
  at: "2026-12-20T09:00:00Z",
});

/** Answers the conversations at `url`, and keeps what is sent. */
function conversations(url: string, ...bodies: string[]) {
  const comments = bodies.map((body, i) => said(`c-${i + 1}`, body));
  const sent: unknown[] = [];
  const reads = { count: 0 };
  server.use(
    http.get(url, ({ request }) => {
      reads.count++;
      const asked = new URL(request.url).searchParams;
      const open = asked.has("resolved") ? [] : comments;
      return HttpResponse.json({
        comments: open,
        threads: open.map((first) => ({
          id: first.id,
          first,
          count: 1,
          lastAt: first.at,
        })),
        version: 1,
        revision: comments.length,
      });
    }),
    http.post(url, async ({ request }) => {
      const draft = (await request.json()) as { body: string };
      sent.push(draft);
      const made = said(`c-${comments.length + 1}`, draft.body);
      comments.push(made);
      return HttpResponse.json(made);
    }),
  );
  return { sent, reads };
}

const plan = (over: object = {}) =>
  coworkPage({
    id: "p-plan",
    title: "Launch plan",
    body: "Ship it on Monday",
    ...over,
  });

async function open(comment?: string) {
  await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({ comment }),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
  return userEvent.setup();
}

const bubble = () => screen.queryByRole("button", { name: BUBBLE });

beforeEach(() => {
  moved.pushed.length = 0;
  moved.refreshed = 0;
  window.localStorage.clear();
});
afterEach(() => vi.useRealTimers());

describe("the address of a conversation", () => {
  it.each([
    [{ org: "acme", page: "p1" }, "/console/orgs/acme/cowork/p1?comment=c%201"],
    [{ share: "s 1" }, "/console/documents/s%201?comment=c%201"],
  ])("is the page's with the comment named: %o", (of, href) => {
    expect(conversationHref(of, "c 1")).toBe(href);
  });
});

describe("the comments of an organization's page", () => {
  it("lists the conversations from the bubble and sends a comment", async () => {
    answerCowork([plan()]);
    const { sent } = conversations(NODE, "Is Monday firm?");
    const user = await open();

    await user.click(await screen.findByRole("button", { name: BUBBLE }));
    const list = within(screen.getByRole("dialog", { name: ALL }));
    expect(await list.findByText("Is Monday firm?")).toBeVisible();
    await user.type(list.getByRole("textbox", { name: WRITE }), "Yes");
    await user.click(list.getByRole("button", { name: SEND }));

    await waitFor(() => expect(sent).toEqual([{ body: "Yes" }]));
    // The flat list the page had is gone.
    expect(screen.queryByRole("region", { name: "Comments" })).toBeNull();
  });

  it("lets a person who may only comment say something", async () => {
    answerCowork([plan({ access: { role: "comment", own: false } })]);
    server.use(answerPermissionChecks(() => "deny"));
    conversations(NODE);
    const user = await open();

    await user.click(await screen.findByRole("button", { name: BUBBLE }));

    expect(
      within(screen.getByRole("dialog", { name: ALL })).getByRole("textbox", {
        name: WRITE,
      }),
    ).toBeVisible();
  });

  it("opens the conversation the address names", async () => {
    answerCowork([plan()]);
    conversations(NODE, "Is Monday firm?");
    await open("c-1");

    const thread = await screen.findByRole("dialog", { name: ALL });
    expect(await within(thread).findByText("Is Monday firm?")).toBeVisible();
    expect(
      within(thread).getByRole("textbox", { name: en["cowork.comment.reply"] }),
    ).toBeVisible();
  });

  it.each([
    ["cannot be reached", () => HttpResponse.error()],
    ["fails", () => problem(500, "internal", "no")],
    ["asks to wait", () => problem(429, "rate_limited", "no")],
  ])("keeps them where the server %s", async (_, answer) => {
    answerCowork([plan()]);
    server.use(http.get(NODE, answer));
    await open();

    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: BUBBLE }));
    expect(
      await within(screen.getByRole("dialog", { name: ALL })).findByRole(
        "alert",
      ),
    ).toHaveTextContent(en["cowork.comment.unread"]);
  });

  it.each([
    ["has no address for them", () => problem(404, "not_found", "no")],
    ["refuses them", () => problem(403, "permission_denied", "no")],
    [
      "answers the flat list alone",
      () => HttpResponse.json({ comments: [said("c-1", "old")] }),
    ],
  ])("draws none where the server %s", async (_, answer) => {
    answerCowork([plan()]);
    server.use(http.get(NODE, answer));
    await open();

    expect(screen.getByText("Ship it on Monday")).toBeVisible();
    expect(bubble()).toBeNull();
    expect(screen.queryByText("old")).toBeNull();
  });
});

const COPY = {
  share: "s-copy",
  kind: "copy",
  owner: "grn:root/iam/user/ada",
  ownerName: "Ada",
  name: "Diary",
  body: "day one",
  version: 1,
  role: "comment",
  changedAt: "2026-12-13T09:00:00Z",
  sharedAt: "2026-12-13T09:00:00Z",
  comments: [],
  commentsState: { open: 1, revision: 1 },
};

const sharedPage = (comment?: string) =>
  SharedPage({
    params: Promise.resolve({ share: "s-copy" }),
    searchParams: Promise.resolve({ comment }),
  });

const openShared = (comment?: string) =>
  renderServerComponent(sharedPage(comment));

/** Answers the shared page as it is now, for the poll to find. */
function sharedNow(over: object = {}) {
  const now = { ...COPY, ...over };
  server.use(http.get(SHARE, () => HttpResponse.json(now)));
  return now;
}

const poll = () => act(() => vi.advanceTimersByTimeAsync(5000));
const watchPolls = () =>
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });

describe("the comments of a page shared with me", () => {
  it("lists them over its lines and sends a comment to the share", async () => {
    server.use(http.get(SHARE, () => HttpResponse.json(COPY)));
    const { sent } = conversations(`${SHARE}/comments`, "A good day");
    await openShared();
    const user = userEvent.setup();

    expect(await screen.findByText("day one")).toBeVisible();
    await user.click(await screen.findByRole("button", { name: BUBBLE }));
    const list = within(screen.getByRole("dialog", { name: ALL }));
    expect(await list.findByText("A good day")).toBeVisible();
    await user.type(list.getByRole("textbox", { name: WRITE }), "Indeed");
    await user.click(list.getByRole("button", { name: SEND }));

    await waitFor(() => expect(sent).toEqual([{ body: "Indeed" }]));
  });

  it("opens the conversation the address names", async () => {
    server.use(http.get(SHARE, () => HttpResponse.json(COPY)));
    conversations(`${SHARE}/comments`, "A good day");
    await openShared("c-1");

    const thread = await screen.findByRole("dialog", { name: ALL });
    expect(await within(thread).findByText("A good day")).toBeVisible();
  });

  it("reads the conversations again once another has said something", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let revision = 1;
    server.use(
      http.get(SHARE, () =>
        HttpResponse.json({
          ...COPY,
          commentsState: { open: revision, revision },
        }),
      ),
    );
    const { reads } = conversations(`${SHARE}/comments`, "A good day");
    await openShared();
    await screen.findByRole("button", { name: BUBBLE });
    await waitFor(() => expect(reads.count).toBeGreaterThan(0));
    const before = reads.count;
    revision = 2;

    await act(() => vi.advanceTimersByTimeAsync(5000));

    // Testing Library's wait is on the interval faked here.
    await vi.waitFor(() => expect(reads.count).toBeGreaterThan(before), 3000);
  });

  it("leaves a page no longer shared", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let shared = true;
    server.use(
      http.get(SHARE, () =>
        shared ? HttpResponse.json(COPY) : problem(404, "not_found", "no"),
      ),
    );
    conversations(`${SHARE}/comments`);
    await openShared();
    shared = false;

    await act(() => vi.advanceTimersByTimeAsync(5000));

    await waitFor(() => expect(moved.refreshed).toBe(1));
  });

  it("opens the conversation of an address that changes", async () => {
    sharedNow();
    conversations(`${SHARE}/comments`, "A good day");
    const view = await openShared();
    await screen.findByRole("button", { name: BUBBLE });
    expect(screen.queryByRole("dialog", { name: ALL })).toBeNull();

    view.rerender(await sharedPage("c-1"));

    const thread = await screen.findByRole("dialog", { name: ALL });
    expect(await within(thread).findByText("A good day")).toBeVisible();
  });

  it("follows the page's name, version, body and role", async () => {
    watchPolls();
    sharedNow({ role: "edit" });
    conversations(`${SHARE}/comments`);
    await openShared();
    expect(screen.getByRole("button", { name: "Edit" })).toBeVisible();

    sharedNow({ role: "view", version: 2, name: "Log", body: "day two" });
    await poll();

    await vi.waitFor(() =>
      expect(screen.getByRole("heading", { name: "Log" })).toBeVisible(),
    );
    expect(screen.getByText("day two")).toBeVisible();
    expect(screen.getByText(/Version 2/)).toHaveTextContent(
      en["cowork.share.view"],
    );
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  });

  it("takes the comment box from one who may no longer comment", async () => {
    watchPolls();
    sharedNow();
    conversations(`${SHARE}/comments`);
    await openShared();
    const user = userEvent.setup({ delay: null });
    await user.click(await screen.findByRole("button", { name: BUBBLE }));
    const list = within(screen.getByRole("dialog", { name: ALL }));
    expect(list.getByRole("textbox", { name: WRITE })).toBeVisible();

    sharedNow({ role: "view" });
    await poll();

    await vi.waitFor(() =>
      expect(list.queryByRole("textbox", { name: WRITE })).toBeNull(),
    );
  });

  it("keeps what is being written as the page moves on", async () => {
    watchPolls();
    sharedNow({ role: "edit" });
    conversations(`${SHARE}/comments`);
    await openShared();
    const user = userEvent.setup({ delay: null });
    await user.click(screen.getByRole("button", { name: "Edit" }));
    const dialog = within(screen.getByRole("alertdialog"));
    const field = dialog.getByRole("textbox", { name: en["cowork.body"] });

    sharedNow({ role: "edit", version: 2, body: "day two" });
    await poll();
    // Untouched, the field follows the page.
    await vi.waitFor(() => expect(field).toHaveValue("day two"));
    await user.type(field, " and mine");
    sharedNow({ role: "edit", version: 3, body: "day three" });
    await poll();

    await vi.waitFor(() =>
      expect(dialog.getByRole("alert")).toHaveTextContent(
        en["cowork.shared.moved"],
      ),
    );
    expect(field).toHaveValue("day two and mine");
    expect(
      document.querySelector<HTMLInputElement>('input[name="version"]'),
    ).toHaveValue("2");

    sharedNow({ role: "comment", version: 3, body: "day three" });
    await poll();

    await vi.waitFor(() =>
      expect(dialog.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    expect(dialog.getByRole("alert")).toHaveTextContent(
      en["cowork.shared.noEdit"],
    );
    expect(field).toHaveValue("day two and mine");
  });

  it("asks nobody to copy their words where the save is merged", async () => {
    watchPolls();
    sharedNow({ kind: "node", org: "acme", role: "edit" });
    conversations(`${SHARE}/comments`);
    await openShared();
    const user = userEvent.setup({ delay: null });
    await user.click(screen.getByRole("button", { name: "Edit" }));
    const dialog = within(screen.getByRole("alertdialog"));
    const field = dialog.getByRole("textbox", { name: en["cowork.body"] });
    await user.type(field, " and mine");

    sharedNow({ kind: "node", org: "acme", role: "edit", version: 2 });
    await poll();

    // The head is outside the dialog, hidden from roles meanwhile.
    await vi.waitFor(() =>
      expect(screen.getByText(/Version 2/)).toBeInTheDocument(),
    );
    expect(dialog.queryByRole("alert")).toBeNull();
  });

  it("offers the page's owner after @", async () => {
    sharedNow();
    conversations(`${SHARE}/comments`);
    await openShared();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: BUBBLE }));
    const list = within(screen.getByRole("dialog", { name: ALL }));

    await user.type(list.getByRole("textbox", { name: WRITE }), "@Ad");

    expect(await screen.findByRole("option", { name: /Ada/ })).toBeVisible();
  });

  it("keeps no unsent words where who writes is not known", async () => {
    server.use(http.get(`${API_URL}/v1/me`, () => HttpResponse.error()));
    sharedNow();
    conversations(`${SHARE}/comments`);
    await openShared();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: BUBBLE }));
    const list = within(screen.getByRole("dialog", { name: ALL }));

    await user.type(list.getByRole("textbox", { name: WRITE }), "half");

    expect(window.localStorage).toHaveLength(0);
  });

  it("draws none where the server has no address for them", async () => {
    server.use(
      http.get(SHARE, () => HttpResponse.json(COPY)),
      http.get(`${SHARE}/comments`, () => problem(404, "not_found", "no")),
    );
    await openShared();

    expect(await screen.findByText("day one")).toBeVisible();
    expect(bubble()).toBeNull();
  });
});
