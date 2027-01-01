import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BotMail } from "@/app/console/_components/bot-mail/bot-mail";
import type {
  BotMailRead,
  MailChoices,
} from "@/app/console/_components/bot-mail/read";
import type { BotEmail } from "@/features/orgs";
import { setBotEmail } from "@/features/orgs/actions";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/features/orgs/actions", async (load) => {
  const actions = await load<typeof import("@/features/orgs/actions")>();
  return { ...actions, setBotEmail: vi.fn(actions.setBotEmail) };
});

const EMAIL = `${API_URL}/v1/orgs/acme/bots/desk/email`;
const JIMIN = { grn: "grn:root/iam/user/jimin", name: "Jimin Lee" };
const SAM = { grn: "grn:root/iam/user/sam", name: "Sam" };
const SALES = { grn: "grn:root/iam/org/acme/group/sales", name: "Sales" };
const AT = "agents.seum.example";

const off: BotEmail = {
  on: false,
  available: true,
  value: "allow",
  addresses: [],
  responsible: SAM,
  readers: [],
  mayRead: true,
  mayConfigure: true,
  version: 0,
  domains: [],
};

const on: BotEmail = {
  ...off,
  on: true,
  addresses: [{ id: "a-1", address: `desk@${AT}`, kind: "own" }],
  version: 4,
};

const choices: MailChoices = {
  domains: [{ id: "d-1", name: AT, label: AT }],
  connects: null,
  people: [SAM, JIMIN],
  teams: [SALES],
  unread: false,
  answerer: {
    settable: true,
    answerer: { id: SAM.grn, name: SAM.name, bot: false },
  },
};

const show = (
  mail: BotEmail,
  more: Partial<MailChoices> = {},
  { answererShown = true, locale = "en" as "en" | "ko" } = {},
) => {
  const draw = (next: BotEmail) => (
    <LocaleProvider locale={locale}>
      <BotMail
        org="acme"
        bot="desk"
        read={{ status: "ok", mail: next, choices: { ...choices, ...more } }}
        answererShown={answererShown}
      />
    </LocaleProvider>
  );
  const { rerender } = render(draw(mail));
  return { reread: (next: BotEmail) => rerender(draw(next)) };
};

const showRead = (read: BotMailRead, locale: "en" | "ko" = "en") =>
  render(
    <LocaleProvider locale={locale}>
      <BotMail org="acme" bot="desk" read={read} answererShown />
    </LocaleProvider>,
  );

let sent: unknown[] = [];

const answer = (reply: () => Response) =>
  server.use(
    http.put(EMAIL, async ({ request }) => {
      sent.push(await request.json());
      return reply();
    }),
  );

const refuse = (status: number, reason?: string) =>
  answer(() => problem(status, "invalid_argument", "refused", { reason }));

beforeEach(() => {
  sent = [];
  answer(() => HttpResponse.json({ ...on, version: 5 }));
});

const mailSwitch = (name = "Mail") => screen.getByRole("switch", { name });
const press = (name: string) =>
  userEvent.click(screen.getByRole("button", { name }));
const save = () => press("Save");
const choose = async (box: string, option: string) => {
  await userEvent.click(screen.getByRole("combobox", { name: box }));
  await userEvent.click(screen.getByRole("option", { name: option }));
};
const readers = () =>
  within(screen.getByRole("list", { name: "Who else can read this mail" }))
    .getAllByRole("listitem")
    .map((item) => item.textContent);

describe("turning a bot's mail on", () => {
  it("takes an address and sends the whole settings in one save", async () => {
    show(off, {
      domains: [
        ...choices.domains,
        { id: "d-2", name: "mail.seum.example", label: "mail.seum.example" },
      ],
    });
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();

    await userEvent.click(mailSwitch());
    await userEvent.type(
      screen.getByRole("textbox", { name: "Address name" }),
      "Desk.One",
    );
    await choose("Domain", "mail.seum.example");
    await choose("Sending", "Always ask");
    await save();

    expect(await screen.findByRole("status")).toHaveTextContent("Saved.");
    expect(sent).toEqual([
      {
        on: true,
        value: "ask",
        version: 0,
        address: { name: "desk.one", domain: "d-2" },
        readers: [],
      },
    ]);
  });

  it("names the version garam answered the last save with", async () => {
    show(on);
    await save();
    await screen.findByRole("status");
    await save();

    await waitFor(() =>
      expect(sent).toMatchObject([{ version: 4 }, { version: 5 }]),
    );
  });

  it("names it again after a save that did not reach the console", async () => {
    show(on);
    await save();
    await screen.findByRole("status");
    vi.mocked(setBotEmail).mockRejectedValueOnce(new Error("offline"));
    await save();
    expect(await screen.findByRole("alert")).toBeVisible();
    await save();

    await waitFor(() =>
      expect(sent).toMatchObject([{ version: 4 }, { version: 5 }]),
    );
  });

  it("keeps to the version it was read at when the page is read again", async () => {
    const { reread } = show(on);
    reread({ ...on, version: 9 });
    await save();

    await waitFor(() => expect(sent).toMatchObject([{ version: 4 }]));
  });

  it("takes an address where the bot has none, before it sends anything", async () => {
    show(off);
    await userEvent.click(mailSwitch());

    expect(
      screen.getByRole("textbox", { name: "Address name" }),
    ).toBeRequired();
  });
});

describe("the address of a bot that had one", () => {
  it("is shown, and is not chosen again", () => {
    show({
      ...on,
      addresses: [
        { id: "a-2", address: `desk+x@${AT}`, kind: "a kind from later" },
        { id: "a-0", address: "old@gone.example", kind: "own" },
        ...on.addresses!,
      ] as BotEmail["addresses"],
    });

    expect(screen.getByText(`desk@${AT}`)).toBeVisible();
    expect(screen.queryByText(/old@gone|desk\+x/)).toBeNull(); // either address
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("can be given another while its domain is not connected", async () => {
    show({
      ...on,
      addresses: [{ id: "a-0", address: "desk@gone.example", kind: "own" }],
    });

    expect(
      screen.getByText(
        "desk@gone.example doesn’t work now. Only if its domain was removed, give the bot another address.",
      ),
    ).toBeVisible();
    // A save of something else leaves the address as it is.
    expect(
      screen.getByRole("textbox", { name: "Address name" }),
    ).not.toBeRequired();
    await save();
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).not.toHaveProperty("address");
  });

  it("is kept where garam refuses another", async () => {
    refuse(409, "email.address_used");
    show({
      ...on,
      addresses: [{ id: "a-0", address: "desk@gone.example", kind: "own" }],
    });
    await userEvent.type(
      screen.getByRole("textbox", { name: "Address name" }),
      "desk",
    );
    await save();

    expect(
      await screen.findByText(
        "The bot keeps desk@gone.example while its domain can come back. Check the domain’s records in Connectors.",
      ),
    ).toBeVisible();
  });
});

describe("who reads a bot's mail", () => {
  it("adds people and teams, and takes one off", async () => {
    show({ ...on, readers: [SALES] });
    expect(readers()).toEqual(["Sales"]);

    await press("Add a reader");
    // Who is responsible reads it already.
    expect(screen.queryByRole("option", { name: "Sam" })).toBeNull();
    await userEvent.click(screen.getByRole("option", { name: "Jimin Lee" }));
    await userEvent.keyboard("{Escape}");
    await press("Remove Sales");
    expect(readers()).toEqual(["Jimin Lee"]);
    await save();

    await waitFor(() => expect(sent).toMatchObject([{ readers: [JIMIN.grn] }]));
  });

  it("finds one by name, and takes off one chosen again", async () => {
    show({ ...on, readers: [SALES] });
    await press("Add a reader");
    await userEvent.type(
      screen.getByRole("combobox", { name: "Search people and teams" }),
      "SAL",
    );

    expect(screen.getAllByRole("option").map((one) => one.textContent)).toEqual(
      ["Sales"],
    );
    await userEvent.click(screen.getByRole("option", { name: "Sales" }));
    await userEvent.keyboard("{Escape}");
    expect(screen.getByText("Only Sam can read it")).toBeVisible();
  });

  it("keeps a reader no longer in the lists until they are removed", async () => {
    show({ ...on, readers: [{ grn: "grn:root/iam/user/gone" }] });

    expect(readers()).toEqual(["No name on record"]);
    await save();
    await waitFor(() =>
      expect(sent).toMatchObject([{ readers: ["grn:root/iam/user/gone"] }]),
    );
  });

  it("says so where who can be added could not be read", () => {
    show(on, { people: [], teams: [], unread: true });

    expect(screen.getByRole("alert")).toHaveTextContent(
      "garam could not read who can be added. Try again.",
    );
    expect(screen.queryByRole("button", { name: "Add a reader" })).toBeNull();
  });
});

describe("turning a bot's mail off", () => {
  it("says what stops, and keeps how it was set", async () => {
    show({ ...on, value: "ask", readers: [JIMIN] });
    await userEvent.click(mailSwitch());

    expect(
      screen.getByText(
        "While this is off, new mail is not kept and nothing is sent. Earlier mail stays.",
      ),
    ).toBeVisible();
    await save();
    await waitFor(() =>
      expect(sent).toEqual([
        { on: false, value: "ask", version: 4, readers: [JIMIN.grn] },
      ]),
    );
  });
});

const WORDS = {
  en: { mail: "Mail", name: "Address name", save: "Save" },
  ko: { mail: "메일", name: "주소 이름", save: "저장" },
};

describe("a save garam refuses", () => {
  it.each(
    [
      {
        reason: "email.address_reserved",
        status: 400,
        en: "This name is reserved. Choose another.",
        ko: "쓸 수 없게 정해 둔 이름입니다. 다른 이름을 골라 주세요.",
      },
      {
        reason: "email.address_used",
        status: 409,
        en: "This name was already used. Choose another.",
        ko: "이미 쓴 이름입니다. 다른 이름을 골라 주세요.",
      },
      {
        reason: "email.domain_state",
        status: 409,
        en: "This domain can’t receive mail now. Choose another, or check its records in Connectors.",
        ko: "이 도메인은 지금 메일을 받을 수 없습니다. 다른 도메인을 고르거나 커넥터에서 레코드를 확인하세요.",
      },
      {
        reason: undefined,
        status: 400,
        en: "Use up to 40 lowercase letters, numbers, dots and hyphens. A dot can’t be first, last or doubled.",
        ko: "영어 소문자, 숫자, 점, 붙임표로 40자까지 쓰세요. 점은 처음과 끝에 오거나 이어질 수 없습니다.",
      },
    ].flatMap((each) => [
      { ...each, locale: "en" as const, text: each.en },
      { ...each, locale: "ko" as const, text: each.ko },
    ]),
  )(
    "says $reason at the address ($locale)",
    async ({ reason, status, locale, text }) => {
      refuse(status, reason);
      show(off, {}, { locale });
      await userEvent.click(mailSwitch(WORDS[locale].mail));
      const box = screen.getByRole("textbox", { name: WORDS[locale].name });
      await userEvent.type(box, "desk.");
      await press(WORDS[locale].save);

      await waitFor(() =>
        expect(box).toHaveAccessibleDescription(expect.stringContaining(text)),
      );
      // What was typed is still there, and the refusal is said once.
      expect(box).toHaveValue("desk.");
      expect(screen.getAllByText(text)).toHaveLength(1);
    },
  );

  it.each(
    [
      {
        reason: "email.responsible",
        en: "Choose who this bot’s asks go to first.",
        ko: "먼저 이 봇의 물음을 받을 사람을 고르세요.",
      },
      {
        reason: "email.reader",
        en: "Someone in the list left or was suspended. Remove them, then save again.",
        ko: "목록에 나갔거나 정지된 사람이 있습니다. 그 사람을 빼고 다시 저장하세요.",
      },
      {
        reason: undefined,
        en: "Give the bot an address.",
        ko: "봇에게 주소를 주세요.",
      },
    ].flatMap((each) => [
      { ...each, locale: "en" as const, text: each.en },
      { ...each, locale: "ko" as const, text: each.ko },
    ]),
  )("says $reason beside Save ($locale)", async ({ reason, locale, text }) => {
    refuse(400, reason);
    show(on, {}, { locale });
    await press(WORDS[locale].save);

    expect(await screen.findByRole("alert")).toHaveTextContent(text);
  });

  it("says what garam says of a refusal it has no words for", async () => {
    answer(() => problem(403, "permission_denied", "not yours to set"));
    show(on);
    await save();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "You don't have permission to do this.",
    );
  });

  it.each([
    [
      "en" as const,
      "Save",
      "Someone else changed these settings. Reload, then change them again.",
      "Reload",
    ],
    [
      "ko" as const,
      "저장",
      "다른 사람이 이 설정을 바꿨습니다. 다시 읽은 뒤 바꿔 주세요.",
      "다시 읽기",
    ],
  ])(
    "offers to read settings another changed again (%s)",
    async (locale, button, text, again) => {
      refuse(409, "email.settings_changed");
      show(on, {}, { locale });
      await userEvent.click(screen.getByRole("button", { name: button }));

      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(text);
      expect(within(alert).getByRole("button", { name: again })).toBeEnabled();
      expect(screen.getAllByText(text)).toHaveLength(1);
    },
  );
});

describe("a bot's mail that cannot be turned on", () => {
  it.each([
    [
      "en" as const,
      "Mail",
      "No domain is ready for bot mail.",
      "Open Connectors",
    ],
    [
      "ko" as const,
      "메일",
      "봇 메일에 쓸 수 있는 도메인이 없습니다.",
      "커넥터 열기",
    ],
  ])(
    "leads who connects domains to Connectors (%s)",
    (locale, title, text, link) => {
      show(
        { ...off, available: false },
        { domains: [], connects: true },
        { locale },
      );

      expect(mailSwitch(title)).toBeDisabled();
      expect(screen.getByText(text)).toBeVisible();
      expect(screen.getByRole("link", { name: link })).toHaveAttribute(
        "href",
        "/console/orgs/acme/connectors#mail-domains",
      );
    },
  );

  it.each([
    [
      "en" as const,
      "Mail",
      "You can turn this on once an administrator connects a company domain.",
    ],
    ["ko" as const, "메일", "관리자가 회사 도메인을 연결하면 켤 수 있습니다."],
  ])("tells anyone else who can (%s)", (locale, title, text) => {
    show(
      { ...off, available: false },
      { domains: [], connects: false },
      { locale },
    );

    expect(mailSwitch(title)).toBeDisabled();
    expect(screen.getByText(text)).toBeVisible();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("can still be turned off once its domain is gone", async () => {
    const { reread } = show(
      { ...on, available: false },
      { domains: [], connects: false },
    );

    expect(mailSwitch()).toBeEnabled();
    expect(screen.queryByRole("combobox", { name: "Domain" })).toBeNull();
    await userEvent.click(mailSwitch());
    await save();
    expect(await screen.findByRole("status")).toHaveTextContent("Saved.");
    expect(sent).toMatchObject([{ on: false }]);

    reread({ ...on, on: false, available: false });
    expect(screen.getByRole("status")).toHaveTextContent("Saved.");
    expect(mailSwitch()).toBeDisabled();
  });
});

describe("a refusal about the address where none can be chosen", () => {
  it("is said beside Save", async () => {
    refuse(409, "email.domain_state");
    show(
      {
        ...on,
        available: false,
        addresses: [{ id: "a-0", address: "desk@gone.example", kind: "own" }],
      },
      { domains: [] },
    );
    await save();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This domain can’t receive mail now.",
    );
  });
});

describe("who a bot's asks go to", () => {
  const nobody = { ...off, responsible: undefined };
  const unanswered = { answerer: { settable: true } };

  it("is named, and chosen here only where nothing else on the page does", () => {
    show(on, {}, { answererShown: false });
    expect(
      screen.getByText("Sam is asked before mail that waits is sent."),
    ).toBeVisible();
    expect(screen.getByRole("combobox", { name: "Asks go to" })).toBeEnabled();
  });

  it("is not chosen twice on a page", () => {
    show(on);
    expect(screen.queryByRole("combobox", { name: "Asks go to" })).toBeNull();
  });

  it("is asked for first where nobody is", async () => {
    show(nobody, unanswered);
    await userEvent.click(mailSwitch());

    expect(
      screen.getByText(
        "Nobody is asked for this bot, so mail can’t be turned on. Choose who its asks go to first.",
      ),
    ).toBeVisible();
    expect(screen.getByText("Nobody else")).toBeVisible();
  });

  it("is only said where a bot's owner answers for it and is gone", async () => {
    show(nobody, { answerer: { settable: false } });
    await userEvent.click(mailSwitch());

    expect(
      screen.getByText("Nobody is responsible for this mail."),
    ).toBeVisible();
  });
});

describe("a bot's mail to who may not set it", () => {
  const rows = () =>
    screen
      .getAllByRole("term")
      .map((term) => [
        term.textContent,
        term.nextElementSibling?.textContent ?? "",
      ]);

  it.each([
    [
      "en" as const,
      "On",
      [
        ["Address", `desk@${AT}`],
        ["Sending", "Always ask"],
        ["Asks go to", "Sam"],
        ["Who else can read this mail", "Jimin Lee, Sales"],
      ],
    ],
    [
      "ko" as const,
      "켜짐",
      [
        ["주소", `desk@${AT}`],
        ["보내기", "항상 물어보기"],
        ["물음을 받을 사람", "Sam"],
        ["함께 볼 사람", "Jimin Lee, Sales"],
      ],
    ],
  ])("shows a reader how it is set (%s)", (locale, state, expected) => {
    showRead(
      {
        status: "ok",
        mail: {
          ...on,
          // A way of sending a later garam may have.
          value: "a word from later" as BotEmail["value"],
          readers: [JIMIN, SALES],
          mayConfigure: false,
        },
        choices: null,
      },
      locale,
    );

    expect(screen.getByText(state)).toBeVisible();
    expect(rows()).toEqual(expected);
    expect(screen.queryByRole("switch")).toBeNull();
  });

  it("shows a member that it is on and who is asked, and no more", () => {
    showRead({
      status: "ok",
      mail: { on: true, responsible: SAM },
      choices: null,
    });

    expect(rows()).toEqual([["Asks go to", "Sam"]]);
  });

  it("says who alone reads it", () => {
    showRead({
      status: "ok",
      mail: { ...on, mayConfigure: false },
      choices: null,
    });

    expect(rows().at(-1)).toEqual([
      "Who else can read this mail",
      "Only Sam can read it",
    ]);
  });
});

describe("what stands above a bot's mail", () => {
  it.each([
    [
      "en" as const,
      "garam could not read this bot’s mail settings. Try again.",
    ],
    ["ko" as const, "이 봇의 메일 설정을 읽지 못했습니다. 다시 시도해 주세요."],
  ])("says it could not be read (%s)", (locale, text) => {
    showRead({ status: "unreachable" }, locale);

    expect(screen.getByRole("alert")).toHaveTextContent(text);
    expect(screen.queryByRole("switch")).toBeNull();
  });

  it("says garam stopped the organization's sending", () => {
    show({ ...on, sendingStopped: true });
    // The words are the mail domains', which say who to ask.
    expect(screen.getByText(/stopped/)).toBeVisible();
  });
});
