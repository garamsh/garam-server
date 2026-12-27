import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Toasts } from "@/app/console/_components/cowork/toasts";
import { dropPorts } from "@/app/console/_components/cowork/ports";
import { ReportShellCowork } from "@/app/console/_components/cowork/report";
import { CoworkColumn } from "@/app/console/_components/cowork/tree-column";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { aliceMembership, API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const BOB = "grn:root/iam/user/bob";
const CAROL = "grn:root/iam/user/carol";

type Page = ReturnType<typeof coworkPage>;

const PLAN = coworkPage({
  id: "p-plan",
  title: "Launch plan",
  body: "Ship it on Monday",
  access: { role: "manage", own: false },
});

/** The page's reads, with two more members to share it with. */
function answer(pages: Page[] = [PLAN]) {
  answerCowork(pages);
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/members`, () =>
      HttpResponse.json([
        aliceMembership,
        { ...aliceMembership, userGrn: BOB, nickname: "Bob", role: "member" },
        {
          ...aliceMembership,
          userGrn: CAROL,
          nickname: "Carol",
          role: "member",
        },
      ]),
    ),
  );
}

type Sent = { recipient: string; role: string; pageOnly?: boolean };

/** `shares` as the server lists them. */
const listed = (shares: Sent[]) =>
  HttpResponse.json({
    shares: shares.map((share) => ({
      pageOnly: false,
      ...share,
      id: share.recipient,
      name: share.recipient,
      bot: false,
      by: aliceMembership.userGrn,
      at: "2026-01-02T03:04:05Z",
    })),
    recipients: [],
    listedOnly: false,
  });

/**
 * Answers the writes of a page's shares and keeps what each sent. What a
 * write was answered well is what the list reads afterwards.
 */
function writes(answered: () => Response = () => HttpResponse.json({})) {
  const sent: unknown[] = [];
  let kept: Sent[] | undefined;
  server.use(
    // Before the first write is answered the list is the case's own.
    http.get(`${BASE}/nodes/:id/sharing`, () => kept && listed(kept)),
    http.put(`${BASE}/nodes/:id/sharing`, async ({ request }) => {
      const body = (await request.json()) as { shares: Sent[] };
      sent.push(body);
      await delay(20);
      const answer = answered();
      if (answer.ok) kept = body.shares;
      return answer;
    }),
  );
  return sent;
}

async function open(node = "p-plan") {
  await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node }),
      searchParams: Promise.resolve({}),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
  return userEvent.setup();
}

type User = ReturnType<typeof userEvent.setup>;

const shareButton = () =>
  screen.getByRole("button", { name: /^(Share|Everyone|\d+ people)/ });

async function add(user: User, name: string) {
  await user.type(
    screen.getByRole("textbox", { name: en["cowork.w.share.add"] }),
    name,
  );
  await user.click(screen.getByRole("button", { name: new RegExp(name) }));
}

const roleButtons = () =>
  screen.queryAllByRole("button", { name: en["cowork.w.role.edit"] });

afterEach(() => dropPorts());

describe("sharing a page", () => {
  it("puts a change onto the list as it is now, not the one drawn", async () => {
    answer();
    let shares: Sent[] = [{ recipient: BOB, role: "view" }];
    const sent = writes();
    server.use(http.get(`${BASE}/nodes/:id/sharing`, () => listed(shares)));
    const user = await open();
    // Another manager takes Bob off after this tab read the list.
    shares = [];

    await user.click(shareButton());
    await add(user, "Carol");

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(
      (sent[0] as { shares: { recipient: string }[] }).shares.map(
        (s) => s.recipient,
      ),
    ).toEqual([CAROL]);
  });

  it.each([
    [403, "permission_denied", /don't have permission/],
    [404, "not_found", /no longer exists/],
    [409, "conflict", /moved on/],
  ])("says a %i and takes the name back off", async (status, kind, said) => {
    answer();
    const sent = writes(() => problem(status, kind, "The page moved on."));
    const user = await open();
    render(<Toasts />);

    await user.click(shareButton());
    await add(user, "Bob");

    await waitFor(() => expect(roleButtons()).toHaveLength(0));
    expect(sent).toHaveLength(1);
    // Lines said by an earlier case may still be up.
    expect((await screen.findAllByText(said)).length).toBeGreaterThan(0);
  });

  it("says who must keep Manage where the last manager is removed", async () => {
    answer();
    writes(() =>
      problem(400, "invalid_argument", "no manager", {
        reason: "cowork.no_manager",
      }),
    );
    const user = await open();
    render(<Toasts />);

    await user.click(shareButton());
    await add(user, "Bob");

    expect(await screen.findByText(en["cowork.noManager"])).toBeInTheDocument();
  });

  it("keeps the first name where a second is added before it is kept", async () => {
    answer();
    const sent = writes();
    const user = await open();

    await user.click(shareButton());
    await add(user, "Bob");
    await add(user, "Carol");

    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent[1]).toEqual({
      shares: [
        { recipient: BOB, role: "edit", pageOnly: false },
        { recipient: CAROL, role: "edit", pageOnly: false },
      ],
    });
  });

  it("keeps the sharer as manager in what follows narrowing a page", async () => {
    answer();
    const sent = writes();
    const user = await open();

    await user.click(shareButton());
    await user.click(
      screen.getByRole("checkbox", { name: /^Only those listed/ }),
    );
    await add(user, "Bob");

    const me = {
      recipient: aliceMembership.userGrn,
      role: "manage",
      pageOnly: false,
    };
    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent).toEqual([
      { shares: [me], listedOnly: true },
      {
        shares: [me, { recipient: BOB, role: "edit", pageOnly: false }],
      },
    ]);
  });

  it("writes nothing over a list it could not read", async () => {
    answer();
    server.use(
      http.get(
        `${BASE}/nodes/:id/sharing`,
        () => problem(403, "permission_denied", "no"),
        { once: true },
      ),
    );
    const sent = writes();
    const user = await open();
    render(<Toasts />);

    await user.click(shareButton());
    await add(user, "Bob");

    expect(
      await screen.findByText(en["cowork.sharingUnread"]),
    ).toBeInTheDocument();
    expect(sent).toHaveLength(0);
  });

  it("shows a page under a restricted one as restricted", async () => {
    const top = coworkPage({ id: "p-top", title: "Private" });
    answer([top, { ...PLAN, parent: "p-top" }]);
    server.use(
      http.get(`${BASE}/nodes/:id/sharing`, ({ params }) =>
        HttpResponse.json(
          params.id === "p-top"
            ? {
                shares: [
                  {
                    id: "s1",
                    recipient: BOB,
                    name: "Bob",
                    bot: false,
                    role: "view",
                    by: BOB,
                    at: "2026-01-02T03:04:05Z",
                  },
                ],
                recipients: [],
                listedOnly: true,
              }
            : {
                shares: [],
                recipients: [],
                listedOnly: false,
                listedAbove: "p-top",
                managers: [aliceMembership.userGrn],
              },
        ),
      ),
    );
    const user = await open();

    // Narrowed from above, its own list is no count of who reaches it.
    await user.click(
      await screen.findByRole("button", { name: /^Share.*Only those listed/ }),
    );

    expect(
      screen.queryByRole("button", { name: /\d+ people/, hidden: true }),
    ).not.toBeInTheDocument();
    const narrowed = screen.getByRole("checkbox", {
      name: /^Only those listed/,
    });
    expect(narrowed).toBeChecked();
    expect(narrowed).toBeDisabled();
  });

  it("says nothing of the narrowing when a list taken from above changes", async () => {
    const top = coworkPage({ id: "p-top", title: "Private" });
    answer([top, { ...PLAN, parent: "p-top" }]);
    server.use(
      http.get(`${BASE}/nodes/:id/sharing`, ({ params }) =>
        HttpResponse.json(
          params.id === "p-top"
            ? {
                shares: [
                  {
                    id: "s1",
                    recipient: BOB,
                    name: "Bob",
                    bot: false,
                    role: "view",
                    by: BOB,
                    at: "2026-01-02T03:04:05Z",
                  },
                ],
                recipients: [],
                listedOnly: true,
              }
            : {
                shares: [],
                recipients: [],
                listedOnly: false,
                listedAbove: "p-top",
                managers: [aliceMembership.userGrn],
              },
        ),
      ),
    );
    const sent = writes();
    const user = await open();

    await user.click(
      await screen.findByRole("button", { name: /^Share.*Only those listed/ }),
    );
    await add(user, "Carol");

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).not.toHaveProperty("listedOnly");
  });

  it("locks the narrowing where the sharing was not read", async () => {
    answer();
    server.use(
      http.get(`${BASE}/nodes/:id/sharing`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    const user = await open();

    await user.click(shareButton());

    expect(
      screen.getByRole("checkbox", { name: /^Only those listed/ }),
    ).toBeDisabled();
  });

  it("offers the organization's teams by name, and no organization role to change", async () => {
    answer();
    const sent = writes();
    const user = await open();

    await user.click(shareButton());
    // The organization's line is words: nothing there opens.
    const everyone = screen.getByText(en["cowork.w.share.org"]).closest("li")!;
    expect(everyone.querySelector("button")).toBeNull();
    await add(user, "Engineering");

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({
      shares: [{ recipient: "grn:acme/iam/group/eng", role: "edit" }],
    });
  });
});

describe("saving a page", () => {
  it.each([
    [403, en["cowork.w.save.denied"]],
    [404, en["cowork.w.save.failed"]],
    [409, en["cowork.w.save.stale"]],
  ])(
    "says a write refused with %i was not kept, and keeps what was typed",
    async (status, words) => {
      answer();
      server.use(
        http.patch(`${BASE}/pages/p-plan`, () =>
          problem(status, "refused", "no"),
        ),
      );
      await open();

      const title = screen.getByRole("textbox", { name: "Title" });
      title.textContent = "Launch plan v2";
      fireEvent.input(title);

      expect(
        await screen.findByText((text) => text.startsWith(words), undefined, {
          timeout: 4000,
        }),
      ).toBeInTheDocument();
      expect(title).toHaveTextContent("Launch plan v2");
    },
  );
});

describe("the share lists a page's opening reads", () => {
  // Nineteen more pages, each shared with someone.
  const OTHERS = Array.from({ length: 19 }, (_, at) =>
    coworkPage({
      id: `p-${at}`,
      title: `Page ${at}`,
      position: `b${at}`,
      shared: true,
    }),
  );

  it("is the open page's alone, with every shared row still marked", async () => {
    answer([PLAN, ...OTHERS]);
    // The share lists the browser asked for, not the server's render: a
    // row's mark asks for none.
    const asked: string[] = [];
    const count = ({ request }: { request: Request }) => {
      const url = new URL(request.url);
      if (url.pathname === "/reads/cowork/getSharing") {
        asked.push(url.searchParams.get("args") ?? "");
      }
    };
    server.events.on("request:start", count);
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN, ...OTHERS]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
      </LocaleProvider>,
    );

    await open();
    await new Promise((done) => setTimeout(done, 100));

    expect(screen.getAllByTitle(en["cowork.w.shareChanged"])).toHaveLength(19);
    // The open page's came with the page.
    expect(asked).toEqual([]);
    server.events.removeListener("request:start", count);
  });
});
