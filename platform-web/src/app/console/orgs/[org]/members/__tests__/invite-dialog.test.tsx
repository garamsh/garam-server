import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { InviteDialog } from "@/app/console/orgs/[org]/members/_components/invite-dialog";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const INVITATIONS = `${API_URL}/v1/orgs/acme/invitations`;

/** An invitation garam issued under `token`, as role `role`. */
function issued(token: string, role = "member") {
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

/** Garam refusing the invitation to a caller without the right. */
function refused() {
  return problem(403, "permission_denied", "permission denied");
}

async function open(user: UserEvent) {
  await user.click(screen.getByRole("button", { name: "Invite a member" }));
  return screen.getByRole("dialog", { name: "Invite a member" });
}

async function chooseRole(user: UserEvent, role: string) {
  await user.click(screen.getByRole("combobox", { name: "Role" }));
  await user.click(await screen.findByRole("option", { name: role }));
}

function roleField() {
  return screen.getByRole("combobox", { name: "Role" });
}

describe("invite dialog", () => {
  it("reveals the link once garam issues it, naming the role it admits as", async () => {
    server.use(http.post(INVITATIONS, () => issued("secret-token", "admin")));
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);

    await chooseRole(user, "Admin");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));

    const reveal = await screen.findByRole("dialog", {
      name: "Invitation link",
    });
    expect(
      within(reveal).getByText(
        "http://localhost:3000/console/invitations/secret-token",
      ),
    ).toBeInTheDocument();
    expect(reveal).toHaveAccessibleDescription(
      "Admits one member as Admin, once.",
    );
    // Not a key (ADR-0357): nothing to tick before it closes.
    expect(within(reveal).queryByRole("checkbox")).toBeNull();
    expect(within(reveal).getByRole("button", { name: "Copy" })).toHaveFocus();
  });

  it("closes on Copy and offers the same link again beside Invite", async () => {
    server.use(http.post(INVITATIONS, () => issued("secret-token")));
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    const reveal = await screen.findByRole("dialog", {
      name: "Invitation link",
    });

    await user.click(within(reveal).getByRole("button", { name: "Copy" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(await navigator.clipboard.readText()).toBe(
      "http://localhost:3000/console/invitations/secret-token",
    );
    await user.click(screen.getByRole("button", { name: "Copied" }));
    expect(
      within(screen.getByRole("dialog", { name: "Invitation link" })).getByText(
        "http://localhost:3000/console/invitations/secret-token",
      ),
    ).toBeInTheDocument();
  });

  it("offers a new invitation on Invite, the last link kept aside", async () => {
    server.use(http.post(INVITATIONS, () => issued("secret-token")));
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);
    await chooseRole(user, "Member");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    // The control: the link is on screen before the dialog closes.
    expect(
      await screen.findByText(
        "http://localhost:3000/console/invitations/secret-token",
      ),
    ).toBeInTheDocument();

    // Escape closes it: a link can be made again, so it is no key.
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    expect(
      screen.getByRole("button", { name: "Invitation link" }),
    ).toBeInTheDocument();
    await open(user);

    expect(roleField()).toHaveTextContent("Member");
    // Choosing the same role again brings back no old link.
    await chooseRole(user, "Member");
    expect(
      screen.queryByRole("dialog", { name: "Invitation link" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/secret-token/)).not.toBeInTheDocument();
  });

  it("drops a refusal once the dialog closes", async () => {
    server.use(http.post(INVITATIONS, () => refused()));
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);
    await chooseRole(user, "Admin");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    // The control: the refusal is the role's error while it is open.
    await waitFor(() =>
      expect(roleField()).toHaveAttribute("aria-invalid", "true"),
    );

    await user.click(screen.getByRole("button", { name: "Close" }));
    await open(user);

    expect(roleField()).not.toHaveAttribute("aria-invalid");
    expect(roleField()).toHaveTextContent("Member");
  });

  it("attaches a refusal to the role and sends the same role again", async () => {
    let refusing = true;
    const roles: unknown[] = [];
    server.use(
      http.post(INVITATIONS, async ({ request }) => {
        roles.push(((await request.json()) as { role: string }).role);
        return refusing ? refused() : issued("secret-token", "admin");
      }),
    );
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);

    await chooseRole(user, "Admin");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));

    await waitFor(() =>
      expect(roleField()).toHaveAttribute("aria-invalid", "true"),
    );
    expect(roleField()).toHaveAccessibleDescription(
      REFUSAL_COPY.permissionDenied,
    );
    expect(roleField()).toHaveTextContent("Admin");

    // The control: submitted again untouched, garam issues it as the
    // same role.
    refusing = false;
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    await screen.findByRole("dialog", { name: "Invitation link" });
    expect(roles).toEqual(["admin", "admin"]);
  });

  it("invites as Member unless another role is chosen", async () => {
    const roles: unknown[] = [];
    server.use(
      http.post(INVITATIONS, async ({ request }) => {
        roles.push(((await request.json()) as { role: string }).role);
        return issued("secret-token");
      }),
    );
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);

    expect(roleField()).toHaveTextContent("Member");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));

    const reveal = await screen.findByRole("dialog", {
      name: "Invitation link",
    });
    expect(reveal).toHaveAccessibleDescription(
      "Admits one member as Member, once.",
    );
    expect(roles).toEqual(["member"]);
  });

  it("draws no role to choose for one who cannot give admin", async () => {
    render(<InviteDialog org="acme" defaultOpen />);

    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.queryByRole("combobox", { name: "Role" })).toBeNull();
  });

  it("opens on arrival where the page asks for it", () => {
    render(<InviteDialog org="acme" defaultOpen admins />);

    expect(
      screen.getByRole("dialog", { name: "Invite a member" }),
    ).toBeInTheDocument();
  });

  it("keeps the form and says so when the API never answers", async () => {
    server.use(http.post(INVITATIONS, () => HttpResponse.error()));
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);

    await chooseRole(user, "Member");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));

    await waitFor(() =>
      expect(roleField()).toHaveAccessibleDescription(REFUSAL_COPY.unreachable),
    );
    expect(
      screen.getByRole("button", { name: "Create invitation" }),
    ).toBeInTheDocument();
  });
});

/** An invitation garam issued under `token` and mailed, as `mail` says. */
/** Garam mailing the invitation: its answer carries no token. */
function mailed() {
  return HttpResponse.json(
    {
      orgGrn: "grn:root/iam/org/acme",
      role: "member",
      expiresAt: "2026-01-09T03:04:05Z",
    },
    { status: 201 },
  );
}

describe("invite dialog where garam mails invitations", () => {
  it("opens on the address, mails it, and says to whom", async () => {
    let body: unknown;
    server.use(
      http.post(INVITATIONS, async ({ request }) => {
        body = await request.json();
        return mailed();
      }),
    );
    const user = userEvent.setup();
    render(<InviteDialog org="acme" mails admins />);
    await open(user);

    const email = screen.getByRole("textbox", { name: "Email" });
    expect(email).toHaveFocus();
    await user.type(email, "ada@example.com");
    await user.click(screen.getByRole("button", { name: "Send invitation" }));

    const sent = await screen.findByRole("dialog", { name: "Invitation sent" });
    expect(sent).toHaveAccessibleDescription(
      "garam mailed ada@example.com an invitation as Member; its link works once.",
    );
    expect(within(sent).getByRole("button", { name: "Done" })).toHaveFocus();
    expect(body).toEqual({ role: "member", email: "ada@example.com" });
  });

  it("makes a link instead under ⋯, sending no address", async () => {
    let body: unknown;
    server.use(
      http.post(INVITATIONS, async ({ request }) => {
        body = await request.json();
        return issued("secret-token");
      }),
    );
    const user = userEvent.setup();
    render(<InviteDialog org="acme" mails admins />);
    await open(user);

    await user.click(
      screen.getByRole("button", { name: "More ways to invite" }),
    );
    await user.click(
      await screen.findByRole("menuitem", { name: "Create a link instead" }),
    );

    const reveal = await screen.findByRole("dialog", {
      name: "Invitation link",
    });
    expect(
      within(reveal).getByText(
        "http://localhost:3000/console/invitations/secret-token",
      ),
    ).toBeInTheDocument();
    expect(body).toEqual({ role: "member" });
  });

  it("keeps the form open and says why where no mail went", async () => {
    server.use(
      http.post(INVITATIONS, () =>
        problem(409, "failed_precondition", "suppressed", {
          reason: "mail_suppressed",
        }),
      ),
    );
    const user = userEvent.setup();
    render(<InviteDialog org="acme" mails admins />);
    await open(user);

    await user.type(
      screen.getByRole("textbox", { name: "Email" }),
      "gone@example.com",
    );
    await user.click(screen.getByRole("button", { name: "Send invitation" }));

    expect(
      await screen.findByText(/bounced or was reported as spam/),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("dialog", { name: "Invite a member" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("dialog", { name: "Invitation sent" }),
    ).toBeNull();
    expect(screen.queryByText(/console\/invitations/)).toBeNull();
  });

  it("asks for no address where garam mails nothing", async () => {
    const user = userEvent.setup();
    render(<InviteDialog org="acme" admins />);
    await open(user);

    expect(screen.queryByRole("textbox", { name: "Email" })).toBeNull();
    expect(
      screen.getByRole("button", { name: "Create invitation" }),
    ).toBeInTheDocument();
  });
});
