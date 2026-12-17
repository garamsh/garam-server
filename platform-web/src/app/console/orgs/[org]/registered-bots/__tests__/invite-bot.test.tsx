import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

import { InviteBot } from "../_components/invite-bot";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

describe("InviteBot", () => {
  it("invites the chosen member under the name typed", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/bot-registrations`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    const user = userEvent.setup();
    render(
      <InviteBot
        org="acme"
        locale="en"
        members={[{ grn: "grn:root/iam/user/ada", label: "Ada" }]}
      />,
    );

    await user.click(
      await screen.findByRole("button", { name: "Invite a member's bot" }),
    );
    await user.selectOptions(screen.getByLabelText("Member"), "Ada");
    await user.type(screen.getByLabelText("Bot name"), "Rex");
    await user.click(screen.getByRole("button", { name: "Send invitation" }));

    await waitFor(() =>
      expect(sent).toEqual([{ user: "grn:root/iam/user/ada", name: "Rex" }]),
    );
  });

  it("is worded in Korean", async () => {
    const user = userEvent.setup();
    render(<InviteBot org="acme" locale="ko" members={[]} />);

    await user.click(
      await screen.findByRole("button", { name: "구성원의 봇 초대" }),
    );

    expect(screen.getByLabelText("봇 이름")).toBeInTheDocument();
  });
});
