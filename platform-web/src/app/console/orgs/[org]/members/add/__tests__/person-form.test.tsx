import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { type ReactNode, useState } from "react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AddMember } from "@/app/console/orgs/[org]/members/add/_components/add-member";
import type { BotSetup } from "@/app/console/orgs/[org]/members/add/_components/bot-form";
import {
  PersonForm,
  type PersonSetup,
  type Sent,
} from "@/app/console/orgs/[org]/members/add/_components/person-form";
import { enter } from "@/testing/enter";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

// The other kind's form, of which only the switch back matters here.
vi.mock("@/app/console/orgs/[org]/members/add/_components/bot-form", () => ({
  BotForm: ({ kinds }: { kinds: ReactNode }) => kinds,
}));

const INVITATIONS = `${API_URL}/v1/orgs/acme/invitations`;
const LINK = "http://localhost:3000/console/invitations/secret-token";

/** An invitation garam answered: a link's token, or none where mailed. */
function invited(token?: string, role = "member") {
  return HttpResponse.json(
    {
      token,
      orgGrn: "grn:root/iam/org/acme",
      role,
      expiresAt: "2026-01-09T03:04:05Z",
    },
    { status: 201 },
  );
}

/** Answers every invitation with `answer` and keeps what was sent. */
function record(answer: () => Response) {
  const sent: unknown[] = [];
  server.use(
    http.post(INVITATIONS, async ({ request }) => {
      sent.push(await request.json());
      return answer();
    }),
  );
  return sent;
}

function Held({ setup }: { setup: PersonSetup }) {
  const [sent, setSent] = useState<Sent>();
  return (
    <PersonForm
      org="acme"
      setup={setup}
      kinds={null}
      cancel={null}
      sent={sent}
      onSent={setSent}
    />
  );
}

function open(setup: Partial<PersonSetup> = {}) {
  render(<Held setup={{ mails: false, admins: true, ...setup }} />);
}

const create = () =>
  screen.getByRole("button", { name: "Copy invitation link" });

afterEach(cleanup);

describe("inviting a person", () => {
  it("shows the link and copies it, naming the role it admits as", async () => {
    const sent = record(() => invited("secret-token", "admin"));
    const user = userEvent.setup();
    open();
    expect(screen.getByRole("radio", { name: "Member" })).toBeChecked();

    await user.click(screen.getByRole("radio", { name: "Admin" }));
    await user.click(create());

    expect(await screen.findByText(LINK)).toBeInTheDocument();
    expect(
      screen.getByText("Admits one member as Admin, once."),
    ).toBeInTheDocument();
    expect(await navigator.clipboard.readText()).toBe(LINK);
    expect(sent).toEqual([{ role: "admin" }]);
  });

  it("keeps the link while the other kind is looked at", async () => {
    record(() => invited("secret-token"));
    const user = userEvent.setup();
    render(
      <AddMember
        org="acme"
        kind="person"
        person={{ mails: false, admins: true }}
        bot={{} as BotSetup}
      />,
    );
    await user.click(create());
    expect(await screen.findByText(LINK)).toBeInTheDocument();

    await user.click(screen.getByRole("radio", { name: "Bot" }));
    expect(screen.queryByText(LINK)).toBeNull();
    await user.click(screen.getByRole("radio", { name: "Person" }));

    expect(screen.getByText(LINK)).toBeInTheDocument();
  });

  it("offers Member alone to one who cannot give admin", () => {
    open({ admins: false });

    expect(screen.getByRole("radio", { name: "Member" })).toBeInTheDocument();
    expect(screen.queryByRole("radio", { name: "Admin" })).toBeNull();
  });

  it("says a refusal and sends the same role again", async () => {
    let refusing = true;
    const sent = record(() =>
      refusing
        ? problem(403, "permission_denied", "permission denied")
        : invited("secret-token", "admin"),
    );
    const user = userEvent.setup();
    open();

    await user.click(screen.getByRole("radio", { name: "Admin" }));
    await user.click(create());

    expect(
      await screen.findByText(REFUSAL_COPY.permissionDenied),
    ).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Admin" })).toBeChecked();

    refusing = false;
    await user.click(create());
    expect(await screen.findByText(LINK)).toBeInTheDocument();
    expect(sent).toEqual([{ role: "admin" }, { role: "admin" }]);
  });

  it("says so when the API never answers", async () => {
    server.use(http.post(INVITATIONS, () => HttpResponse.error()));
    const user = userEvent.setup();
    open();

    await user.click(create());

    expect(
      await screen.findByText(REFUSAL_COPY.unreachable),
    ).toBeInTheDocument();
    expect(create()).toBeEnabled();
  });

  it("says how long a link holds, and asks for no address", () => {
    open();

    expect(
      screen.getByText("The link admits one person and expires in 7 days."),
    ).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Email" })).toBeNull();
  });
});

describe("inviting a person where garam mails invitations", () => {
  it("opens on the address, mails it, and says to whom", async () => {
    const sent = record(() => invited());
    const user = userEvent.setup();
    open({ mails: true });

    const email = screen.getByRole("textbox", { name: "Email" });
    expect(email).toHaveFocus();
    await enter(user, email, "ada@example.com");
    await user.click(screen.getByRole("button", { name: "Send invitation" }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      "garam mailed ada@example.com an invitation as Member; its link works once.",
    );
    expect(sent).toEqual([{ role: "member", email: "ada@example.com" }]);
    expect(screen.queryByText(/console\/invitations/)).toBeNull();
  });

  it("makes a link instead under ⋯, sending no address", async () => {
    const sent = record(() => invited("secret-token"));
    const user = userEvent.setup();
    open({ mails: true });

    await user.click(
      screen.getByRole("button", { name: "More ways to invite" }),
    );
    await user.click(
      await screen.findByRole("menuitem", { name: "Create a link instead" }),
    );

    expect(await screen.findByText(LINK)).toBeInTheDocument();
    expect(sent).toEqual([{ role: "member" }]);
  });

  it("says why where no mail went, and shows no link", async () => {
    server.use(
      http.post(INVITATIONS, () =>
        problem(409, "failed_precondition", "suppressed", {
          reason: "mail_suppressed",
        }),
      ),
    );
    const user = userEvent.setup();
    open({ mails: true });

    await enter(
      user,
      screen.getByRole("textbox", { name: "Email" }),
      "gone@example.com",
    );
    await user.click(screen.getByRole("button", { name: "Send invitation" }));

    expect(
      await screen.findByText(/bounced or was reported as spam/),
    ).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
    expect(screen.queryByText(/console\/invitations/)).toBeNull();
  });
});
