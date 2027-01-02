import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import StaffAccessPage from "@/app/console/orgs/[org]/settings/staff/page";
import { rememberDraft } from "@/app/console/orgs/[org]/settings/staff/_components/draft";
import type { AccessLogLine, StaffGrant } from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const said = vi.hoisted(() => ({ locale: "en" as Locale }));

vi.mock("next/navigation", async (original) => ({
  ...(await original<typeof import("next/navigation")>()),
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw Object.assign(new Error(`NEXT_REDIRECT:${url}`), {
      digest: "NEXT_REDIRECT",
    });
  },
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/settings/staff",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => said.locale,
}));
vi.mock("@/lib/time-zone-server", () => ({ readTimeZone: async () => "UTC" }));

const ORG = `${API_URL}/v1/orgs/acme`;
const GRANTS = `${ORG}/staff-grants`;
const PAGE = "/console/orgs/acme/settings/staff";
const ID = "0190f3a1-0000-7000-8000-000000000001";
const MINE = "0190f3a1-0000-7000-8000-00000000aaaa";
const THEIRS = "0190f3a1-0000-7000-8000-000000c0ffee";

const grant = (over: Partial<StaffGrant> = {}): StaffGrant => ({
  id: ID,
  state: "active",
  allowedBy: { grn: alice.grn, name: "Alice" },
  reason: "The bot stops",
  startedAt: "2027-01-01T09:00:00Z",
  endsAt: "2027-01-04T09:00:00Z",
  ...over,
});

const allowed = (...grants: StaffGrant[]) =>
  server.use(http.get(GRANTS, () => HttpResponse.json({ grants })));

/** Answers the tasks Alice may read, those done and not. */
function tasksOfMine() {
  const read = vi.fn();
  server.use(
    http.get(`${API_URL}/v1/me/tasks`, ({ request }) => {
      const query = new URL(request.url).searchParams;
      read(query.toString());
      const list = `${query.get("as") ?? "mine"}/${query.get("done") ?? "open"}`;
      const tasks =
        {
          "mine/open": [{ id: MINE, title: "Fix the login" }],
          "reader/true": [{ id: "r1", title: "Login page words" }],
        }[list] ?? [];
      return HttpResponse.json({ tasks });
    }),
    http.get(`${ORG}/tasks`, ({ request }) => {
      const id = new URL(request.url).searchParams.get("id");
      return HttpResponse.json({
        tasks: id === MINE ? [{ id: MINE, title: "Fix the login" }] : [],
      });
    }),
  );
  return read;
}

/** Records what is asked to be allowed, answered with `answer`. */
function asked(
  answer: () => Response = () => HttpResponse.json(grant(), { status: 201 }),
) {
  const sent = vi.fn();
  const told = async ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    sent(`${request.method} ${path}`, await request.json());
    return answer();
  };
  server.use(http.post(GRANTS, told), http.put(`${GRANTS}/:grant`, told));
  return sent;
}

const old = () =>
  problem(403, "permission_denied", "old", { reason: "sign_in_again" });

function draw(query: Record<string, string> = {}) {
  window.history.replaceState(
    null,
    "",
    `${PAGE}?${new URLSearchParams(query)}`,
  );
  return renderServerComponent(
    StaffAccessPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(query),
    }),
    {
      wrapper: ({ children }) => (
        <LocaleProvider locale={said.locale}>{children}</LocaleProvider>
      ),
    },
  );
}

const button = (name: string | RegExp) => screen.getByRole("button", { name });

/** Opens the window an owner allows in. */
async function open(name = "Allow access") {
  const user = userEvent.setup();
  await user.click(button(name));
  const dialog = within(await screen.findByRole("alertdialog"));
  return {
    user,
    dialog,
    send: dialog.getByRole("button", { name }),
    reason: dialog.getByRole("textbox", { name: "Reason" }),
    find: dialog.getByRole("textbox", { name: "Tasks" }),
    team: () => dialog.getByRole("checkbox", { name: "Engineering" }),
    days: (name: string) => dialog.getByRole("radio", { name }),
  };
}

beforeEach(() => {
  said.locale = "en";
  allowed();
});
afterEach(() => {
  window.sessionStorage.clear();
});

describe("the access of garam's staff", () => {
  it.each([
    [
      "en",
      [
        "Garam staff access",
        "Garam staff cannot open your content unless you allow it. They can only read, and access ends by itself.",
        "Without access, they can still see names, settings and permission rules.",
        "Not allowed",
      ],
    ],
    [
      "ko",
      [
        "가람 직원의 접근",
        "허락하지 않으면 가람 직원은 내용을 열 수 없습니다. 읽기만 할 수 있고 때가 되면 저절로 끝납니다.",
        "허락하지 않아도 이름, 설정, 권한 규칙은 가람 직원이 볼 수 있습니다.",
        "허락하지 않음",
      ],
    ],
  ] as const)("says its rule in %s", async (locale, words) => {
    said.locale = locale;
    await draw();

    for (const one of words) {
      expect(screen.getByText(one)).toBeInTheDocument();
    }
  });

  it.each([
    [
      "en",
      "Allow access",
      "Opens its documents and bot settings. Tasks are not included.",
      "Tasks",
      "Find by title or paste a task link",
      "Not shared with you (…c0ffee)",
    ],
    [
      "ko",
      "접근 허락",
      "문서와 봇 설정이 열립니다. 할 일은 들어가지 않습니다.",
      "할 일",
      "제목으로 찾거나 할 일 링크를 붙여 넣으세요",
      "나에게 공유되지 않음 (…c0ffee)",
    ],
  ] as const)(
    "says in its window what each opens, in %s",
    async (locale, allow, team, tasks, find, theirs) => {
      said.locale = locale;
      tasksOfMine();
      await draw();
      const user = userEvent.setup();
      await user.click(button(allow));
      const dialog = within(await screen.findByRole("alertdialog"));

      expect(dialog.getByText(team)).toBeInTheDocument();
      const field = dialog.getByRole("textbox", { name: tasks });
      expect(field).toHaveAttribute("placeholder", find);
      await user.type(field, `grn:acme/iam/task/${THEIRS}`);
      expect(await dialog.findByText(theirs)).toBeInTheDocument();
    },
  );

  it.each([
    ["who is no owner", () => problem(403, "permission_denied", "no")],
    ["a garam that offers it not", () => problem(404, "not_found", "no")],
  ])("is no page for %s", async (_, answer) => {
    server.use(http.get(GRANTS, answer));

    await expect(draw()).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says that garam did not answer, and offers nothing", async () => {
    server.use(http.get(GRANTS, () => HttpResponse.error()));
    await draw();

    expect(screen.getByRole("alert")).toHaveTextContent("Cannot reach the API");
    expect(screen.queryByRole("button")).toBeNull();
  });
});

describe("allowing", () => {
  it("waits for a scope, a reason and an end", async () => {
    await draw();
    const { user, send, reason, team, days } = await open();

    expect(send).toBeDisabled();
    await user.click(team());
    await user.type(reason, "The bot stops");
    expect(send).toBeDisabled();
    await user.click(days("3 days"));
    expect(send).toBeEnabled();
    await user.clear(reason);
    await user.type(reason, "  ");
    expect(send).toBeDisabled();
    await user.type(reason, "x");
    expect(send).toBeEnabled();
    await user.click(team());
    expect(send).toBeDisabled();
  });

  it("asks for what was chosen, and closes", async () => {
    tasksOfMine();
    const sent = asked();
    await draw();
    const { user, dialog, send, reason, find, team, days } = await open();

    await user.click(team());
    await user.click(dialog.getByRole("checkbox", { name: /Frontend/ }));
    await user.type(find, "login");
    await user.click(
      await dialog.findByRole("button", { name: "Add Fix the login" }),
    );
    await user.type(reason, " The bot stops ");
    await user.click(days("1 day"));
    await user.click(send);

    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(sent.mock.calls).toEqual([
      [
        "POST /v1/orgs/acme/staff-grants",
        {
          reason: "The bot stops",
          days: 1,
          groups: [{ group: "eng", opens: ["documents", "bots"] }],
          projects: [{ project: "frontend", opens: ["documents", "bots"] }],
          tasks: [MINE],
        },
      ],
    ]);
    expect(window.sessionStorage).toHaveLength(0);
  });

  it("says why garam refused, and keeps what was chosen", async () => {
    asked(() => problem(404, "not_found", "no such team"));
    await draw();
    const { user, dialog, send, reason, team, days } = await open();
    await user.click(team());
    await user.type(reason, "Help");
    await user.click(days("7 days"));
    await user.click(send);

    expect(await dialog.findByRole("alert")).toBeInTheDocument();
    expect(team()).toBeChecked();
    expect(reason).toHaveValue("Help");
    expect(days("7 days")).toBeChecked();
    expect(send).toBeEnabled();
  });

  it("keeps what was chosen over a new sign-in, and allows by another press", async () => {
    const sent = asked(old);
    const { unmount } = await draw();
    const first = await open();
    await first.user.click(first.team());
    await first.user.type(first.reason, "Help");
    await first.user.click(first.days("3 days"));
    // The browser leaves here; a test sees the redirect thrown.
    const left = vi.spyOn(console, "error").mockImplementation(() => {});
    window.addEventListener("error", (event) => event.preventDefault(), {
      once: true,
    });
    await expect(
      (async () => {
        await first.user.click(first.send);
        await waitFor(() => expect(window.sessionStorage).toHaveLength(1));
      })(),
    ).resolves.toBeUndefined();
    left.mockRestore();
    unmount();
    sent.mockClear();

    await draw({ resume: "1" });

    const dialog = within(await screen.findByRole("alertdialog"));
    expect(dialog.getByRole("checkbox", { name: "Engineering" })).toBeChecked();
    expect(dialog.getByRole("textbox", { name: "Reason" })).toHaveValue("Help");
    expect(dialog.getByRole("radio", { name: "3 days" })).toBeChecked();
    expect(sent).not.toHaveBeenCalled();
    expect(window.location.search).toBe("");
    expect(window.sessionStorage).toHaveLength(0);
  });

  it.each([
    ["an address alone", () => {}],
    [
      "what somebody else chose",
      () =>
        rememberDraft("acme", "grn:root/iam/user/bob", {
          things: [],
          tasks: [],
          reason: "Bob's",
        }),
    ],
    [
      "what was chosen for another organization",
      () =>
        rememberDraft("other", alice.grn, {
          things: [],
          tasks: [],
          reason: "Other's",
        }),
    ],
  ])("opens no window for %s", async (_, before) => {
    before();
    await draw({ resume: "1" });

    await waitFor(() => expect(window.location.search).toBe(""));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(window.sessionStorage).toHaveLength(0);
  });
});

describe("picking tasks", () => {
  it("finds those the owner may read by title, done ones and ones they read", async () => {
    const read = tasksOfMine();
    await draw();
    const { user, dialog, find } = await open();
    await user.type(find, "LOGIN");

    expect(
      await dialog.findByRole("button", { name: "Add Fix the login" }),
    ).toBeInTheDocument();
    expect(
      dialog.getByRole("button", { name: "Add Login page words" }),
    ).toBeInTheDocument();
    expect(read.mock.calls.flat().sort()).toEqual([
      "org=acme",
      "org=acme&as=reader",
      "org=acme&as=reader&done=true",
      "org=acme&done=true",
    ]);
    await user.clear(find);
    await user.type(find, "payroll");
    expect(
      dialog.getByText("No task you can read has this title."),
    ).toBeInTheDocument();
  });

  it("takes the first by Enter, lists it, and takes it out again", async () => {
    tasksOfMine();
    const sent = asked();
    await draw();
    const { user, dialog, find, team, reason, days, send } = await open();
    await user.click(team());
    await user.type(reason, "Help");
    await user.click(days("1 day"));
    expect(send).toBeEnabled();
    await user.type(find, "fix the");
    await dialog.findByRole("button", { name: "Add Fix the login" });
    await user.keyboard("{Enter}");

    expect(sent).not.toHaveBeenCalled();
    expect(find).toHaveValue("");
    await user.type(find, "fix the");
    expect(
      dialog.queryByRole("button", { name: "Add Fix the login" }),
    ).toBeNull();
    await user.click(
      dialog.getByRole("button", { name: "Remove Fix the login" }),
    );
    expect(
      dialog.getByRole("button", { name: "Add Fix the login" }),
    ).toBeInTheDocument();
  });

  it("adds one by its link that is not shared with the owner", async () => {
    tasksOfMine();
    const sent = asked();
    await draw();
    const { user, dialog, find, reason, days, send } = await open();
    await user.click(find);
    await user.paste(`grn:acme/iam/task/${THEIRS}#comment=c1`);
    await user.click(
      await dialog.findByRole("button", {
        name: "Add Not shared with you (…c0ffee)",
      }),
    );
    await user.type(reason, "Help");
    await user.click(days("1 day"));
    await user.click(send);

    await waitFor(() => expect(sent).toHaveBeenCalled());
    expect(sent.mock.calls[0]?.[1]).toMatchObject({ tasks: [THEIRS] });
  });

  it.each([
    "grn:other/iam/task/0190f3a1-0000-7000-8000-000000c0ffee",
    "grn:acme/iam/document/0190f3a1-0000-7000-8000-000000c0ffee",
    "https://example.com/somewhere",
  ])("takes %s for no task here", async (link) => {
    tasksOfMine();
    await draw();
    const { user, dialog, find } = await open();
    await user.click(find);
    await user.paste(link);

    expect(
      await dialog.findByText("This is not a link of a task here."),
    ).toBeInTheDocument();
    expect(dialog.queryByRole("button", { name: /^Add/ })).toBeNull();
  });

  it("says that tasks could not be read, and reads them again", async () => {
    server.use(http.get(`${API_URL}/v1/me/tasks`, () => HttpResponse.error()));
    await draw();
    const { user, dialog, find, reason } = await open();
    await user.type(find, "login");
    expect(
      await dialog.findByText(
        "Tasks could not be read. Try again in a moment.",
      ),
    ).toBeInTheDocument();

    tasksOfMine();
    await user.click(reason);
    await user.click(find);
    expect(
      await dialog.findByRole("button", { name: "Add Fix the login" }),
    ).toBeInTheDocument();
  });
});

describe("a grant that runs", () => {
  const running = () =>
    grant({
      groups: [
        { group: "eng", name: "Engineering", opens: ["documents", "bots"] },
      ],
      projects: [{ project: "gone", opens: ["bots"] }],
      tasks: [{ id: MINE, title: "Fix the login" }, { id: THEIRS }],
    });

  it("says what it opens, why, who allowed it and until when", async () => {
    allowed(running(), grant({ id: "past", state: "ended" }));
    await draw();

    const row = within(screen.getByRole("list", { name: "Access" }));
    expect(row.getAllByRole("listitem")).toHaveLength(1);
    for (const words of [
      /^Allowed until Jan 4, 2027, 9:00/,
      "Engineering: documents and bot settings",
      "gone: bot settings",
      "Task: Fix the login",
      "Task: Not shared with you (…c0ffee)",
      "Reason: The bot stops",
      "Allowed by Alice",
    ]) {
      expect(row.getByText(words)).toBeInTheDocument();
    }
    expect(screen.queryByText("Not allowed")).toBeNull();
    expect(screen.queryByRole("button", { name: "Allow access" })).toBeNull();
  });

  it("is offered to be ended where its state is not known", async () => {
    allowed(grant({ state: "paused" as StaffGrant["state"] }));
    await draw();

    expect(screen.getByText(/^Unknown state, until Jan 4/)).toBeInTheDocument();
    expect(button("End access now")).toBeEnabled();
  });

  it("is changed with a new end, and what it opened kept", async () => {
    allowed(running());
    const sent = asked(() => HttpResponse.json(grant({ id: "next" })));
    await draw();
    const { user, dialog, send, team, days } = await open("Change");

    expect(team()).toBeChecked();
    expect(dialog.getByRole("checkbox", { name: /^gone/ })).toBeChecked();
    expect(send).toBeDisabled();
    await user.click(days("7 days"));
    await user.click(send);

    await waitFor(() => expect(sent).toHaveBeenCalled());
    expect(sent.mock.calls).toEqual([
      [
        `PUT /v1/orgs/acme/staff-grants/${ID}`,
        {
          reason: "The bot stops",
          days: 7,
          groups: [{ group: "eng", opens: ["documents", "bots"] }],
          projects: [{ project: "gone", opens: ["bots"] }],
          tasks: [MINE, THEIRS],
        },
      ],
    ]);
  });

  it("is ended by a press that says what it does, with no sign-in", async () => {
    allowed(running());
    const ended = vi.fn();
    server.use(
      http.delete(`${GRANTS}/:grant`, ({ params }) => {
        ended(params.grant);
        return new HttpResponse(null, { status: 204 });
      }),
    );
    await draw();
    const user = userEvent.setup();
    await user.click(button("End access now"));
    const dialog = within(
      await screen.findByRole("alertdialog", { name: "End access now?" }),
    );
    expect(ended).not.toHaveBeenCalled();
    await user.click(dialog.getByRole("button", { name: "End access now" }));

    await waitFor(() => expect(ended.mock.calls).toEqual([[ID]]));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  });
});

describe("what garam's staff read", () => {
  const line = (over: Partial<AccessLogLine>): AccessLogLine => ({
    id: "s1",
    at: "2027-01-02T10:00:00Z",
    who: { kind: "staff", name: "Kim Garam" },
    kind: "staff",
    event: "staff.read",
    result: "allowed",
    undoable: false,
    ...over,
  });
  const log = (lines: AccessLogLine[], nextPageToken?: string) => ({
    lines,
    nextPageToken,
    deniedSince: "2026-01-01T00:00:00Z",
    openedWithheld: false,
  });

  it("is listed with who and when, after the access ended too", async () => {
    allowed(grant({ state: "ended" }));
    const query = vi.fn();
    server.use(
      http.get(`${ORG}/access-log`, ({ request }) => {
        query(new URL(request.url).searchParams);
        return HttpResponse.json(
          log([
            line({
              item: { grn: "grn:acme/iam/document/d1", name: "Launch plan" },
            }),
            line({ id: "s2", item: { grn: `grn:acme/iam/task/${THEIRS}` } }),
            line({
              id: "s3",
              event: "staff.listed",
              count: 12,
              item: { grn: "grn:acme/iam/group/eng", name: "Engineering" },
            }),
            line({ id: "s4", item: { grn: "grn:root/iam/org/acme" } }),
          ]),
        );
      }),
    );
    await draw();

    const rows = within(
      screen.getByRole("list", { name: "What garam staff read" }),
    ).getAllByRole("listitem");
    expect(rows.map((row) => row.textContent)).toEqual([
      expect.stringMatching(/^Launch planKim Garam · Jan 2, 2027, 10:00/),
      expect.stringMatching(/^Task \(…c0ffee\)Kim Garam/),
      expect.stringMatching(/^Engineering.*· A list of 12$/),
      expect.stringMatching(/^All of Acme/),
    ]);
    const first = query.mock.calls[0]?.[0] as URLSearchParams;
    expect(first.getAll("kind")).toEqual(["staff"]);
    // An end alone reads all that is kept, and not the last week.
    expect(first.get("to")).not.toBeNull();
    expect(first.get("from")).toBeNull();
  });

  it("leads to what was read before, of the list as it stood", async () => {
    const query = vi.fn();
    server.use(
      http.get(`${ORG}/access-log`, ({ request }) => {
        const asked = new URL(request.url).searchParams;
        query(asked.get("pageToken"), asked.get("to"));
        return HttpResponse.json(log([line({})], "t/1"));
      }),
    );
    await draw();
    const href = screen
      .getByRole("link", { name: "Older" })
      .getAttribute("href");
    const next = new URL(href ?? "", "https://garam.test").searchParams;
    expect(next.get("after")).toBe("t/1");
    expect(next.get("until")).toBe(query.mock.calls[0]?.[1]);

    await draw(Object.fromEntries(next));
    expect(query).toHaveBeenLastCalledWith("t/1", next.get("until"));
  });

  it.each([
    [
      "garam did not answer",
      () => HttpResponse.error(),
      /can't show what garam staff read/,
    ],
    [
      "who may not read the log",
      () => problem(403, "permission_denied", "no"),
      /what garam staff read/,
    ],
  ])("says that it cannot be shown: %s", async (_, answer, words) => {
    server.use(http.get(`${ORG}/access-log`, answer));
    await draw();

    expect(screen.getByRole("alert")).toHaveTextContent(words);
    expect(screen.queryByText("Nothing yet.")).toBeNull();
    expect(button("Allow access")).toBeEnabled();
  });
});
