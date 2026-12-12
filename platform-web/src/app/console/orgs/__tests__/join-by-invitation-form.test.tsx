import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  JoinByInvitationForm,
  invitationTokenOf,
} from "@/app/console/orgs/_components/join-by-invitation-form";

const route = vi.hoisted(() => ({ push: vi.fn() }));

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: route.push }),
}));

const TOKEN = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a6978";

describe("invitationTokenOf", () => {
  it("reads the token from the link the people page hands out", () => {
    expect(
      invitationTokenOf(
        `https://console.garam.sh/console/invitations/${TOKEN}`,
      ),
    ).toBe(TOKEN);
    expect(
      invitationTokenOf(
        `  http://localhost:3000/console/invitations/${TOKEN}/ `,
      ),
    ).toBe(TOKEN);
  });

  it("takes a bare token as it is", () => {
    expect(invitationTokenOf(TOKEN)).toBe(TOKEN);
  });

  // The two cases above are the control: the same token, accepted
  // where the path is the invitation's.
  it("refuses anything that is not an invitation link or token", () => {
    for (const value of [
      "",
      "   ",
      `https://console.garam.sh/console/orgs/${TOKEN}`,
      `https://console.garam.sh/console/invitations/${TOKEN}/accept`,
      "https://console.garam.sh/console/invitations/..%2F..%2Fsessions",
      "https://console.garam.sh/console/invitations/",
      "//evil.example/console",
      "Not A Token",
    ]) {
      expect(invitationTokenOf(value), value).toBeNull();
    }
  });
});

describe("join by invitation form", () => {
  beforeEach(() => route.push.mockClear());

  it("opens the console's invitation page for a pasted link", async () => {
    render(<JoinByInvitationForm />);

    await userEvent.type(
      screen.getByLabelText("Invitation link"),
      `https://elsewhere.example/console/invitations/${TOKEN}`,
    );
    await userEvent.click(screen.getByRole("button", { name: "Join" }));

    expect(route.push).toHaveBeenCalledWith(`/console/invitations/${TOKEN}`);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("says what is wrong and goes nowhere for something else", async () => {
    render(<JoinByInvitationForm />);

    await userEvent.type(
      screen.getByLabelText("Invitation link"),
      "https://evil.example/phish",
    );
    await userEvent.click(screen.getByRole("button", { name: "Join" }));

    expect(route.push).not.toHaveBeenCalled();
    expect(
      screen.getByText("That isn't an invitation link."),
    ).toBeInTheDocument();
  });
});
