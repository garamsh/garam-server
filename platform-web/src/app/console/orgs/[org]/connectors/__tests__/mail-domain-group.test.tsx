import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { MailDomainGroup } from "@/app/console/orgs/[org]/connectors/_components/mail-domain-group";
import { LocaleProvider } from "@/lib/messages/locale-context";
import {
  foundAs,
  mailDomain,
  proofRecord,
  receivingRecord,
} from "@/testing/mocks/email-domains";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ prefetch: () => {} }),
}));

beforeEach(() => {
  language.value = "en";
});

const LIST = `${API_URL}/v1/orgs/acme/email-domains`;

const answer = (body: object) =>
  server.use(http.get(LIST, () => HttpResponse.json(body)));

const signedInAs = (address: string) =>
  server.use(
    http.get(`${API_URL}/v1/me/sign-ins`, () =>
      HttpResponse.json({ ways: [], address }),
    ),
  );

const renderGroup = async () =>
  renderServerComponent(
    Promise.resolve(
      <LocaleProvider locale={language.value}>
        {await MailDomainGroup({ org: "acme" })}
      </LocaleProvider>,
    ),
  );

async function offered() {
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Connect domain" }));
  return screen.getByLabelText<HTMLInputElement>("Domain for bot mail").value;
}

describe("the mail domains group", () => {
  it("says none is connected, apart from a list it could not read", async () => {
    const empty = await renderGroup();
    expect(screen.getByText(/^No domain yet\./)).toBeInTheDocument(); // the sentence goes on to what one is for
    empty.unmount();

    server.use(http.get(LIST, () => HttpResponse.error()));
    await renderGroup();

    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.queryByText(/^No domain yet\./)).toBeNull(); // as above
    expect(screen.queryByRole("button", { name: "Connect domain" })).toBeNull();
  });

  it("is not drawn where garam has no mail service", async () => {
    server.use(
      http.get(LIST, () =>
        problem(409, "conflict", "no mail", { reason: "email_unconfigured" }),
      ),
    );

    const { container } = await renderGroup();

    expect(container).toBeEmptyDOMElement();
  });

  it("says a list the caller may not read was refused", async () => {
    server.use(http.get(LIST, () => problem(403, "permission_denied", "no")));

    await renderGroup();

    expect(
      screen.getByText("You can't view this organization's mail domains"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Connect domain" })).toBeNull();
  });

  it.each([
    ["en", "Waiting for records", mailDomain()],
    ["ko", "레코드 기다리는 중", mailDomain()],
    ["en", "Can’t connect yet", mailDomain({ blockedBy: "other_value" })],
    ["ko", "아직 연결할 수 없음", mailDomain({ blockedBy: "other_value" })],
    ["en", "Connected", mailDomain({ state: "connected" })],
    ["ko", "연결됨", mailDomain({ state: "connected" })],
    [
      "en",
      "Can’t receive mail",
      mailDomain({
        state: "connected",
        records: foundAs("absent", receivingRecord),
      }),
    ],
    [
      "ko",
      "메일을 받을 수 없음",
      mailDomain({
        state: "connected",
        records: foundAs("wrong", receivingRecord),
      }),
    ],
    ["en", "Checking again", mailDomain({ state: "doubted" })],
    ["ko", "다시 확인하는 중", mailDomain({ state: "doubted" })],
    ["en", "Mail is stopped", mailDomain({ state: "stopped" })],
    ["ko", "메일이 멈춤", mailDomain({ state: "stopped" })],
    ["en", "Not working", mailDomain({ state: "resting" })],
    ["ko", "작동하지 않음", mailDomain({ state: "resting" })],
  ] as const)("says in %s that a domain is: %s", async (lang, word, domain) => {
    language.value = lang;
    answer({ domains: [domain] });

    await renderGroup();

    const row = screen.getByRole("listitem");
    expect(within(row).getByText(word)).toBeInTheDocument();
    expect(
      within(row).getByRole("link", { name: "agents.seum.example" }),
    ).toHaveAttribute("href", "/console/orgs/acme/connectors/mail-domains/d-1");
  });

  it("reads every page and leaves out a connection that ended", async () => {
    server.use(
      http.get(LIST, ({ request }) =>
        new URL(request.url).searchParams.has("pageToken")
          ? HttpResponse.json({
              domains: [mailDomain({ id: "d-3", name: "bots.seum.example" })],
              sendingStopped: true,
            })
          : HttpResponse.json({
              domains: [
                mailDomain(),
                mailDomain({ id: "d-2", state: "ended" }),
              ],
              nextPageToken: "more",
            }),
      ),
    );

    await renderGroup();

    expect(screen.getAllByRole("link").map((one) => one.textContent)).toEqual([
      "agents.seum.example",
      "bots.seum.example",
    ]);
    expect(
      screen.getByText(
        "Sending is stopped for your organization. Contact support.",
      ),
    ).toBeInTheDocument();
  });

  it("shows a name of other letters as read and as DNS has it", async () => {
    answer({ domains: [mailDomain({ name: "agents.xn--vj4b64h.example" })] });

    await renderGroup();

    const row = screen.getByRole("listitem");
    expect(
      within(row).getByRole("link", { name: "agents.세움.example" }),
    ).toBeInTheDocument();
    expect(
      within(row).getByText("agents.xn--vj4b64h.example"),
    ).toBeInTheDocument();
  });

  it("offers a subdomain of the address the person signed in with", async () => {
    signedInAs("dana@seum.example");

    await renderGroup();

    expect(await offered()).toBe("agents.seum.example");
  });

  it("offers nothing for a public mailbox", async () => {
    signedInAs("dana@gmail.com");

    await renderGroup();

    expect(await offered()).toBe("");
  });

  it("offers nothing where that subdomain is listed already", async () => {
    signedInAs("dana@seum.example");
    answer({ domains: [mailDomain({ records: [proofRecord] })] });

    await renderGroup();

    expect(await offered()).toBe("");
  });
});

describe("mail nobody is responsible for", () => {
  const UNOWNED = `${API_URL}/v1/orgs/acme/unowned-email`;
  const DESK = {
    bot: { grn: "grn:root/iam/org/acme/bot/desk", name: "Desk" },
    addresses: [
      { id: "a-1", address: "desk@agents.seum.example", kind: "own" },
      { id: "a-2", address: "front@agents.seum.example", kind: "own" },
    ],
  };
  const GONE = {
    bot: { grn: "grn:root/iam/org/acme/bot/gone" },
    addresses: [
      { id: "a-3", address: "gone@agents.seum.example", kind: "own" },
    ],
  };

  const unowned = (body: object) =>
    server.use(http.get(UNOWNED, () => HttpResponse.json(body)));

  beforeEach(() => answer({ domains: [mailDomain()] }));

  it.each([
    ["en" as const, "Mail nobody is responsible for"],
    ["ko" as const, "맡은 사람이 없는 메일"],
  ])("is not drawn where there is none (%s)", async (locale, title) => {
    language.value = locale;
    await renderGroup();
    expect(screen.queryByRole("region", { name: title })).toBeNull();

    unowned({ bots: [DESK] });
    await renderGroup();
    expect(screen.getByRole("region", { name: title })).toBeVisible();
  });

  it("lists every page, and a bot that is gone by its address", async () => {
    server.use(
      http.get(UNOWNED, ({ request }) =>
        HttpResponse.json(
          new URL(request.url).searchParams.get("pageToken") === "next"
            ? { bots: [GONE] }
            : { bots: [DESK], nextPageToken: "next" },
        ),
      ),
    );
    await renderGroup();

    const list = screen.getByRole("list", {
      name: "Mail nobody is responsible for",
    });
    const [desk, gone] = within(list).getAllByRole("listitem");
    expect(desk).toHaveTextContent("Desk");
    expect(desk).toHaveTextContent(
      "desk@agents.seum.example, front@agents.seum.example",
    );
    expect(within(gone!).getAllByText("gone@agents.seum.example")).toHaveLength(
      1,
    );
  });

  it("is given to a person once they are told what they will read", async () => {
    const sent: unknown[] = [];
    server.use(
      http.put(
        `${API_URL}/v1/orgs/acme/bots/desk/email/responsible`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({ on: false });
        },
      ),
    );
    unowned({ bots: [DESK] });
    await renderGroup();
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("combobox", {
        name: "Who is responsible for Desk’s mail",
      }),
    );
    await user.click(screen.getByRole("option", { name: "Alice" }));
    expect(sent).toEqual([]);
    const dialog = screen.getByRole("alertdialog");
    await user.click(within(dialog).getByRole("button", { name: "Change" }));

    await waitFor(() =>
      expect(sent).toEqual([{ responsible: "grn:root/iam/user/alice" }]),
    );
  });

  it("says what garam refused", async () => {
    server.use(
      http.put(`${API_URL}/v1/orgs/acme/bots/desk/email/responsible`, () =>
        problem(503, "unavailable", "down"),
      ),
    );
    unowned({ bots: [DESK] });
    await renderGroup();
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("combobox", {
        name: "Who is responsible for Desk’s mail",
      }),
    );
    await user.click(screen.getByRole("option", { name: "Alice" }));
    await user.click(screen.getByRole("button", { name: "Change" }));

    expect(await screen.findByRole("alert")).toBeVisible();
  });

  it("says a list or the people that could not be read", async () => {
    server.use(http.get(UNOWNED, () => problem(503, "unavailable", "down")));
    await renderGroup();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "the mail nobody is responsible for",
    );
    cleanup();

    // An outage of both is said once.
    server.use(http.get(LIST, () => problem(503, "unavailable", "down")));
    await renderGroup();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    cleanup();
    answer({ domains: [mailDomain()] });

    unowned({ bots: [DESK] });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        problem(503, "unavailable", "down"),
      ),
    );
    await renderGroup();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "garam could not read who can be added. Try again.",
    );
    expect(screen.queryByRole("combobox")).toBeNull();
  });
});
