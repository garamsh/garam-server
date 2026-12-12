import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

import { AskBot } from "../_components/ask-bot";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

describe("AskBot", () => {
  it("asks the chosen member with the name and SOUL written", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/orgs/acme/bot-creation-requests`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    const user = userEvent.setup();
    render(
      <AskBot
        org="acme"
        locale="en"
        members={[{ grn: "grn:root/iam/user/ada", label: "Ada" }]}
      />,
    );

    await user.click(
      await screen.findByRole("button", {
        name: "Ask a member to create a bot",
      }),
    );
    await user.selectOptions(screen.getByLabelText("Member"), "Ada");
    await user.type(screen.getByLabelText("Bot name"), "Release helper");
    await user.type(screen.getByLabelText("SOUL"), "You keep the notes.");
    await user.click(screen.getByRole("button", { name: "Send request" }));

    await waitFor(() =>
      expect(sent).toEqual([
        {
          user: "grn:root/iam/user/ada",
          name: "Release helper",
          soul: "You keep the notes.",
        },
      ]),
    );
  });

  it("says what the server refused", async () => {
    server.use(
      http.post(`${API_URL}/orgs/acme/bot-creation-requests`, () =>
        HttpResponse.json(
          { kind: "resource_exhausted", message: "too many" },
          { status: 429 },
        ),
      ),
    );
    const user = userEvent.setup();
    render(
      <AskBot
        org="acme"
        locale="en"
        members={[{ grn: "grn:root/iam/user/ada", label: "Ada" }]}
      />,
    );

    await user.click(
      await screen.findByRole("button", {
        name: "Ask a member to create a bot",
      }),
    );
    await user.selectOptions(screen.getByLabelText("Member"), "Ada");
    await user.type(screen.getByLabelText("Bot name"), "Helper");
    await user.type(screen.getByLabelText("SOUL"), "Helps.");
    await user.click(screen.getByRole("button", { name: "Send request" }));

    expect(await screen.findByRole("alert")).toBeInTheDocument();
  });

  it("is worded in Korean", async () => {
    const user = userEvent.setup();
    render(<AskBot org="acme" locale="ko" members={[]} />);

    await user.click(
      await screen.findByRole("button", {
        name: "구성원에게 봇 만들기 요청",
      }),
    );

    expect(screen.getByLabelText("봇 이름")).toBeInTheDocument();
    expect(screen.getByLabelText(/^SOUL/)).toBeInTheDocument();
  });
});
