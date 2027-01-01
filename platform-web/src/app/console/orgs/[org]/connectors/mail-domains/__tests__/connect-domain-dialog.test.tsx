import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ConnectDomainDialog } from "@/app/console/orgs/[org]/connectors/mail-domains/_components/connect-domain-dialog";
import type { Locale } from "@/lib/locale";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { enter } from "@/testing/enter";
import { mailDomain } from "@/testing/mocks/email-domains";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

// Throws as Next.js's own does, so nothing runs after it.
const redirect = vi.hoisted(() =>
  vi.fn(() => {
    throw new Error("NEXT_REDIRECT");
  }),
);
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({ redirect, unstable_rethrow: () => {} }));

const PATH = `${API_URL}/v1/orgs/acme/email-domains`;

const WORDS = {
  en: { connect: "Connect domain", field: "Domain for bot mail" },
  ko: { connect: "도메인 연결", field: "봇 메일에 쓸 도메인" },
};

/** Opens the dialog and asks for `name` in it. */
async function ask(name: string, locale: Locale = "en") {
  const user = userEvent.setup();
  const words = WORDS[locale];
  render(
    <LocaleProvider locale={locale}>
      <ConnectDomainDialog org="acme" />
    </LocaleProvider>,
  );
  await user.click(screen.getByRole("button", { name: words.connect }));
  const dialog = within(screen.getByRole("dialog"));
  const field = dialog.getByLabelText<HTMLInputElement>(words.field);
  await enter(user, field, name);
  const send = () =>
    user.click(dialog.getByRole("button", { name: words.connect }));
  await send();
  return { user, dialog, field, send };
}

const refuse = (status: number, reason: string) =>
  server.use(
    http.post(PATH, () =>
      problem(status, "conflict", "the server's own words", { reason }),
    ),
  );

describe("connecting a mail domain", () => {
  it("asks for a domain that receives, and goes to its page", async () => {
    const posted: unknown[] = [];
    server.use(
      http.post(PATH, async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json(mailDomain(), { status: 201 });
      }),
    );

    await ask(" agents.seum.example ");

    await vi.waitFor(() =>
      expect(redirect).toHaveBeenCalledWith(
        "/console/orgs/acme/connectors/mail-domains/d-1",
      ),
    );
    expect(posted).toEqual([{ name: "agents.seum.example", receives: true }]);
  });

  it.each([
    [
      "en",
      "seum.example already receives mail. Use a subdomain so that mail is not interrupted.",
      "Use agents.seum.example",
    ],
    [
      "ko",
      "seum.example는 이미 메일을 받고 있습니다. 메일이 끊기지 않게 하위 도메인을 쓰세요.",
      "agents.seum.example 쓰기",
    ],
  ] as const)(
    "offers in %s a subdomain of one that receives mail already",
    async (locale, sentence, use) => {
      refuse(409, "email.domain_in_use");

      const { user, dialog, field } = await ask("seum.example", locale);

      expect(await dialog.findByText(sentence)).toBeInTheDocument();
      await user.click(dialog.getByRole("button", { name: use }));
      expect(field).toHaveValue("agents.seum.example");
      expect(dialog.queryByRole("button", { name: use })).toBeNull();
    },
  );

  it("offers no subdomain under one that is agents. already", async () => {
    refuse(409, "email.domain_in_use");

    const { dialog } = await ask("agents.seum.example");

    await dialog.findByText(
      "agents.seum.example already receives mail. Use a subdomain so that mail is not interrupted.",
    );
    expect(
      dialog.queryByRole("button", { name: /^Use / }), // whichever name it gave
    ).toBeNull();
  });

  it.each([
    [
      "en",
      400,
      "email.domain_name",
      "seum can’t be connected. Check the name.",
    ],
    [
      "ko",
      400,
      "email.domain_name",
      "seum은 연결할 수 없습니다. 이름을 확인하세요.",
    ],
    [
      "en",
      409,
      "email.domain_limit",
      "No more domains can be added now. Remove one, or try again later.",
    ],
    [
      "ko",
      409,
      "email.domain_limit",
      "지금은 도메인을 더 추가할 수 없습니다. 하나를 빼거나 나중에 다시 해 보세요.",
    ],
    ["en", 409, "email.domain_state", "seum is already in the list."],
    ["ko", 409, "email.domain_state", "seum은 이미 목록에 있습니다."],
  ] as const)(
    "says in %s why garam answered %i %s, and keeps the name",
    async (locale, status, reason, sentence) => {
      refuse(status, reason);

      const { dialog, field } = await ask("seum", locale);

      expect(await dialog.findByText(sentence)).toBeInTheDocument();
      expect(field).toHaveValue("seum");
      expect(field).toBeInvalid();
    },
  );

  it("says it could not ask where garam did not answer", async () => {
    server.use(http.post(PATH, () => HttpResponse.error()));

    const { dialog, field } = await ask("seum.example");

    await vi.waitFor(() => expect(field).toBeInvalid());
    expect(dialog.queryByText(/already receives mail/)).toBeNull(); // the sentence opens with the name
  });
});
