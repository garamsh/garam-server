import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ConsoleCrumbs } from "@/app/console/_components/frame/crumbs";
import MailDomainPage from "@/app/console/orgs/[org]/connectors/mail-domains/[domain]/page";
import { LocaleProvider } from "@/lib/messages/locale-context";
import {
  foundAs,
  mailDomain,
  proofRecord,
  receivingRecord,
  signingRecord,
} from "@/testing/mocks/email-domains";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
const redirect = vi.hoisted(() =>
  vi.fn(() => {
    throw new Error("NEXT_REDIRECT");
  }),
);
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect,
  unstable_rethrow: () => {},
  usePathname: () => "/console/orgs/acme/connectors/mail-domains/d-1",
  useParams: () => ({ org: "acme", domain: "d-1" }),
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ push: () => {}, prefetch: () => {} }),
  useSelectedLayoutSegments: () => [],
}));

beforeEach(() => {
  language.value = "en";
});

const ONE = `${API_URL}/v1/orgs/acme/email-domains/d-1`;

type Domain = ReturnType<typeof mailDomain>;

async function renderPage(domain?: Domain) {
  if (domain !== undefined) {
    server.use(http.get(ONE, () => HttpResponse.json(domain)));
  }
  const page = await MailDomainPage({
    params: Promise.resolve({ org: "acme", domain: "d-1" }),
  });
  return renderServerComponent(
    Promise.resolve(
      <LocaleProvider locale={language.value}>
        <ConsoleCrumbs />
        {page}
      </LocaleProvider>,
    ),
  );
}

/** The table's row that holds `value`. */
const rowOf = (value: string) => {
  const row = screen.getByText(value).closest("tr");
  if (row === null) throw new Error(`no row holds ${value}`);
  return within(row);
};

const HINT = {
  en: "Mail you already use at seum.example keeps working as before. We check every few minutes, so you can close this page.",
  ko: "seum.example에서 이미 쓰는 메일은 전과 같이 됩니다. 몇 분마다 확인하니 이 화면은 닫아도 됩니다.",
};

const connected = (...records: Domain["records"] & object) =>
  mailDomain({ state: "connected", records });
const stopped = (...records: Domain["records"] & object) =>
  mailDomain({ state: "stopped", records });

describe("a mail domain's page", () => {
  it.each([
    [
      mailDomain(),
      "Add these 3 records where you manage seum.example.",
      "seum.example를 관리하는 곳에 레코드 3개를 추가하세요.",
    ],
    [
      mailDomain({ records: [proofRecord] }),
      "Add this record where you manage seum.example.",
      "seum.example를 관리하는 곳에 이 레코드를 추가하세요.",
    ],
    [
      mailDomain({ blockedBy: "other_value" }),
      "This domain is connected to another organization. If it is yours now, delete the old _garam record and add the one below.",
      "이 도메인은 다른 조직에 연결되어 있습니다. 지금 이 조직의 것이라면 예전 _garam 레코드를 지우고 아래 레코드를 추가하세요.",
    ],
    [
      mailDomain({ blockedBy: "other_mail" }),
      "Mail for agents.seum.example still goes to another service. Delete that service’s MX record where you manage seum.example.",
      "agents.seum.example의 메일이 아직 다른 서비스로 갑니다. seum.example를 관리하는 곳에서 그 서비스의 MX 레코드를 지우세요.",
    ],
    [
      mailDomain({ blockedBy: "something_later" }),
      "A record that is not in the list below keeps agents.seum.example from connecting. Delete the one that conflicts with it where you manage seum.example.",
      "아래 목록에 없는 레코드 때문에 agents.seum.example를 연결하지 못했습니다. seum.example를 관리하는 곳에서 아래 레코드와 부딪히는 것을 지우세요.",
    ],
    [
      connected(...foundAs("right", proofRecord, receivingRecord)),
      "Connected. Bots can use addresses at agents.seum.example.",
      "연결되었습니다. 봇이 agents.seum.example 주소를 쓸 수 있습니다.",
    ],
    [
      mailDomain({ state: "connected", receives: false }),
      "Connected. Bots can send mail from agents.seum.example.",
      "연결되었습니다. 봇이 agents.seum.example에서 메일을 보낼 수 있습니다.",
    ],
    [
      connected(...foundAs("absent", receivingRecord)),
      "Bots can’t receive mail. The MX record is missing where you manage seum.example.",
      "봇이 메일을 받을 수 없습니다. seum.example를 관리하는 곳에 MX 레코드가 없습니다.",
    ],
    [
      connected(...foundAs("wrong", receivingRecord)),
      "Bots can’t receive mail. The MX record is wrong where you manage seum.example.",
      "봇이 메일을 받을 수 없습니다. seum.example를 관리하는 곳의 MX 레코드가 틀렸습니다.",
    ],
    [
      mailDomain({ state: "doubted" }),
      "The last check did not find every record. Mail from bots waits until the next one, in a few minutes.",
      "지난 확인에서 찾지 못한 레코드가 있습니다. 몇 분 뒤 다시 확인할 때까지 봇이 보내는 메일은 기다립니다.",
    ],
    [
      stopped(
        ...foundAs("absent", proofRecord),
        ...foundAs("right", receivingRecord),
      ),
      "Mail is stopped. 1 record is missing where you manage seum.example.",
      "메일이 멈췄습니다. seum.example를 관리하는 곳에 레코드 1개가 없습니다.",
    ],
    [
      stopped(...foundAs("absent", proofRecord, signingRecord)),
      "Mail is stopped. 2 records are missing where you manage seum.example.",
      "메일이 멈췄습니다. seum.example를 관리하는 곳에 레코드 2개가 없습니다.",
    ],
    [
      stopped(...foundAs("wrong", proofRecord)),
      "Mail is stopped. 1 record is wrong where you manage seum.example.",
      "메일이 멈췄습니다. seum.example를 관리하는 곳의 레코드 1개가 틀렸습니다.",
    ],
    [
      stopped(...foundAs("wrong", proofRecord, signingRecord)),
      "Mail is stopped. 2 records are wrong where you manage seum.example.",
      "메일이 멈췄습니다. seum.example를 관리하는 곳의 레코드 2개가 틀렸습니다.",
    ],
    [
      stopped(
        ...foundAs("wrong", proofRecord),
        ...foundAs("absent", signingRecord),
      ),
      "Mail is stopped. 2 records are missing or wrong where you manage seum.example.",
      "메일이 멈췄습니다. seum.example를 관리하는 곳의 레코드 2개가 없거나 틀렸습니다.",
    ],
    [
      stopped(proofRecord),
      "Mail is stopped. We could not find the records of agents.seum.example.",
      "메일이 멈췄습니다. agents.seum.example의 레코드를 찾지 못했습니다.",
    ],
    [
      mailDomain({ state: "ended" }),
      "This domain is no longer connected. Mail that bots received stays. To use it again, connect it again.",
      "이 도메인은 이제 연결되어 있지 않습니다. 봇이 받은 메일은 남습니다. 다시 쓰려면 다시 연결하세요.",
    ],
    [
      mailDomain({ state: "resting" }),
      "This domain is not working.",
      "이 도메인은 지금 작동하지 않습니다.",
    ],
  ])("says how it stands in both languages: %#", async (domain, en, ko) => {
    const shown = await renderPage(domain);
    expect(screen.getByText(en)).toBeInTheDocument();
    const waits = domain.state === "pending";
    expect(screen.queryAllByText(HINT.en)).toHaveLength(waits ? 1 : 0);
    shown.unmount();

    language.value = "ko";
    await renderPage(domain);
    expect(screen.getByText(ko)).toBeInTheDocument();
    expect(screen.queryAllByText(HINT.ko)).toHaveLength(waits ? 1 : 0);
  });

  it("lists each record by what it is for, and what was found of it", async () => {
    await renderPage(
      mailDomain({
        records: [
          { ...proofRecord, found: "right" },
          { ...receivingRecord, found: "wrong", seen: ["old.mail.example"] },
          { ...signingRecord, found: "absent" },
          {
            type: "TXT",
            name: "later.example",
            value: "later",
            purpose: "new",
          },
        ],
      }),
    );

    expect(
      screen.getAllByRole("rowheader").map((one) => one.textContent),
    ).toEqual([
      "Shows that Acme owns the domain",
      "Lets bots receive mail",
      "Lets bots send mail that is not marked as spam",
    ]);
    expect(rowOf("garam-domain=one").getByText("Correct")).toBeInTheDocument();
    const mx = rowOf("inbound.mail.example");
    expect(mx.getByText("Wrong value")).toBeInTheDocument();
    expect(mx.getByText("Priority 10")).toBeInTheDocument();
    expect(
      mx.getByText(
        "We found old.mail.example. Replace it with the value above. If both are there, delete the old one.",
      ),
    ).toBeInTheDocument();
    expect(
      rowOf("key.sign.example").getByText("Not found yet"),
    ).toBeInTheDocument();
    expect(rowOf("later").getByText("Not checked yet")).toBeInTheDocument();
  });

  it("words the records in Korean", async () => {
    language.value = "ko";

    await renderPage(
      mailDomain({
        records: [
          { ...proofRecord, found: "right" },
          { ...receivingRecord, found: "wrong", seen: ["old.mail.example"] },
          { ...signingRecord, found: "absent" },
        ],
      }),
    );

    expect(
      screen.getAllByRole("rowheader").map((one) => one.textContent),
    ).toEqual([
      "Acme가 도메인의 주인임을 보입니다",
      "봇이 메일을 받게 합니다",
      "봇이 보낸 메일이 스팸으로 가지 않게 합니다",
    ]);
    expect(rowOf("garam-domain=one").getByText("맞음")).toBeInTheDocument();
    expect(
      rowOf("inbound.mail.example").getByText(
        "찾은 값은 old.mail.example입니다. 위의 값으로 바꾸세요. 둘 다 있으면 예전 것을 지우세요.",
      ),
    ).toBeInTheDocument();
    expect(
      rowOf("key.sign.example").getByText("아직 못 찾음"),
    ).toBeInTheDocument();
  });

  it("is named by its domain in the heading and the crumbs", async () => {
    await renderPage(mailDomain({ name: "agents.xn--vj4b64h.example" }));

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      "agents.세움.example",
    );
    expect(
      screen.getByText("Written agents.xn--vj4b64h.example in DNS"),
    ).toBeInTheDocument();
    const crumbs = within(
      screen.getByRole("navigation", { name: "Breadcrumb" }),
    );
    expect(crumbs.getByText("agents.세움.example")).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(crumbs.getByRole("link", { name: "Connectors" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors",
    );
  });

  it("says when it was looked at and when it ends", async () => {
    await renderPage(
      mailDomain({
        lookedAt: "2026-11-01T02:00:00Z",
        endsAt: "2026-11-08T02:00:00Z",
      }),
    );

    const said = (term: string) =>
      screen
        .getByText(term)
        .nextElementSibling?.querySelector("time")
        ?.getAttribute("datetime");
    expect(said("Last checked")).toBe("2026-11-01T02:00:00.000Z");
    expect(said("Ends if records are not found by")).toBe(
      "2026-11-08T02:00:00.000Z",
    );
  });

  it("copies every record under the domain and what to do", async () => {
    const user = userEvent.setup();
    await renderPage(mailDomain());

    await user.click(screen.getByRole("button", { name: "Copy all" }));

    expect(
      await screen.findByRole("button", { name: "Copied" }),
    ).toBeInTheDocument();
    expect((await navigator.clipboard.readText()).split("\n")).toEqual([
      "agents.seum.example",
      "Add these records where you manage seum.example.",
      "",
      "TXT\t_garam.agents.seum.example\tgaram-domain=one",
      "MX\tagents.seum.example\t10 inbound.mail.example",
      "CNAME\tkey._domainkey.agents.seum.example\tkey.sign.example",
    ]);
  });

  it("has garam look at the records now", async () => {
    let asked = 0;
    server.use(
      http.post(`${ONE}/check`, () => {
        asked += 1;
        return HttpResponse.json(mailDomain());
      }),
    );
    const user = userEvent.setup();
    await renderPage(mailDomain());

    await user.click(screen.getByRole("button", { name: "Check now" }));

    await vi.waitFor(() => expect(asked).toBe(1));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it.each([
    [
      "en",
      "Check now",
      "The records were just checked. Try again in a minute.",
    ],
    ["ko", "지금 확인", "방금 확인했습니다. 1분 뒤에 다시 해 보세요."],
  ] as const)(
    "says in %s that it was just checked",
    async (lang, button, sentence) => {
      language.value = lang;
      server.use(
        http.post(`${ONE}/check`, () =>
          problem(429, "rate_limited", "no", {
            reason: "email.looked_recently",
          }),
        ),
      );
      const user = userEvent.setup();
      await renderPage(mailDomain());

      await user.click(screen.getByRole("button", { name: button }));

      expect(await screen.findByRole("alert")).toHaveTextContent(sentence);
    },
  );

  const openRemoval = async (domain: Domain) => {
    const user = userEvent.setup();
    await renderPage(domain);
    await user.click(
      screen.getByRole("button", { name: "Actions of agents.seum.example" }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Remove domain" }));
    return { user, dialog: within(screen.getByRole("alertdialog")) };
  };

  const LOST =
    "Mail sent to these addresses is lost until you delete the MX record.";
  const bots = [
    { grn: "grn:acme/iam/agent/mina", name: "Mina" },
    { grn: "grn:acme/iam/agent/desk" },
  ];

  it("names every bot whose address stops, then removes it", async () => {
    let removed = 0;
    server.use(
      http.delete(ONE, () => {
        removed += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const { user, dialog } = await openRemoval(
      mailDomain({ state: "connected", bots, botCount: 5 }),
    );

    expect(
      dialog.getAllByRole("listitem").map((one) => one.textContent),
    ).toEqual(["Mina", "desk", "and 3 more"]);
    expect(
      dialog.getByText("Mail they already received stays."),
    ).toBeInTheDocument();
    expect(dialog.getByText(LOST)).toBeInTheDocument();
    await user.click(dialog.getByRole("button", { name: "Remove domain" }));
    await vi.waitFor(() =>
      expect(redirect).toHaveBeenCalledWith(
        "/console/orgs/acme/connectors#mail-domains",
      ),
    );
    expect(removed).toBe(1);
  });

  it("tells no bot from bots garam did not name", async () => {
    const none = await openRemoval(mailDomain({ bots: [], botCount: 0 }));
    expect(
      none.dialog.getByText("No bot has an address at agents.seum.example."),
    ).toBeInTheDocument();
    expect(none.dialog.queryByText(LOST)).toBeNull();
  });

  it("says bots garam did not name lose their address", async () => {
    const { dialog } = await openRemoval(mailDomain());

    expect(
      dialog.getByText(
        "Bots with an address at agents.seum.example can no longer use it.",
      ),
    ).toBeInTheDocument();
    expect(dialog.getByText(LOST)).toBeInTheDocument();
  });

  it("keeps the dialog and says why a removal was refused", async () => {
    server.use(http.delete(ONE, () => problem(403, "permission_denied", "no")));
    const { user, dialog } = await openRemoval(mailDomain({ bots }));

    await user.click(dialog.getByRole("button", { name: "Remove domain" }));

    expect(await dialog.findByRole("alert")).toBeInTheDocument();
  });

  it("does nothing with one that ended, and lists no records", async () => {
    await renderPage(mailDomain({ state: "ended" }));

    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says it was refused or not answered, never that there is none", async () => {
    server.use(http.get(ONE, () => problem(403, "permission_denied", "no")));
    const refused = await renderPage();
    expect(
      screen.getByText("You can't view this organization's mail domains"),
    ).toBeInTheDocument();
    refused.unmount();

    server.use(http.get(ONE, () => HttpResponse.error()));
    await renderPage();
    expect(screen.getByRole("alert")).toBeInTheDocument();
  });

  it("is not found where garam has no mail service", async () => {
    server.use(
      http.get(ONE, () =>
        problem(409, "conflict", "no", { reason: "email_unconfigured" }),
      ),
    );

    await expect(renderPage()).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
