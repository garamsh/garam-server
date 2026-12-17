import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

import { WithdrawRequest } from "../_components/withdraw-request";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

describe("WithdrawRequest", () => {
  it("withdraws the named request", async () => {
    const withdrawn: string[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/bot-creation-requests/:request/withdraw`,
        ({ params }) => {
          withdrawn.push(String(params.request));
          return HttpResponse.json({});
        },
      ),
    );
    const user = userEvent.setup();
    render(<WithdrawRequest org="acme" request="req-1" locale="en" />);

    await user.click(await screen.findByRole("button", { name: "Withdraw" }));
    await user.click(
      within(await screen.findByRole("alertdialog")).getByRole("button", {
        name: "Withdraw",
      }),
    );

    await waitFor(() => expect(withdrawn).toEqual(["req-1"]));
  });
});
