import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

import { ReviewActions } from "../_components/review-actions";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

function renderActions(
  state: "requested" | "invited" | "active",
  soulVersion: number | undefined,
  locale: "en" | "ko" = "en",
  decides = true,
) {
  return render(
    <ReviewActions
      org="acme"
      bot="ivy"
      state={state}
      soulVersion={soulVersion}
      decides={decides}
      locale={locale}
    />,
  );
}

const names = () => screen.getAllByRole("button").map((b) => b.textContent);

describe("ReviewActions", () => {
  it("offers accept and refuse for a request that carries a SOUL", async () => {
    renderActions("requested", 4);
    await waitFor(() => expect(names()).toEqual(["Accept bot", "Refuse bot"]));
  });

  it("offers only refuse for an invitation, which has no SOUL to accept", async () => {
    renderActions("invited", undefined);
    await waitFor(() => expect(names()).toEqual(["Refuse bot"]));
  });

  it("offers only ending for an active registration", async () => {
    renderActions("active", 2);
    await waitFor(() => expect(names()).toEqual(["End registration"]));
  });

  it("offers the owner only the end of an active registration, worded for them (ADR-0309)", async () => {
    const ended: string[] = [];
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/registered-bots/ivy`,
        ({ request }) => {
          ended.push(request.method);
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    const user = userEvent.setup();
    renderActions("active", 2, "en", false);

    await user.click(
      await screen.findByRole("button", { name: "End registration" }),
    );
    expect(
      screen.getByText(/The bot and its memory stay with you/),
    ).toBeInTheDocument();
    await user.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "End registration",
      }),
    );

    await waitFor(() => expect(ended).toEqual(["DELETE"]));
  });

  it("offers the owner nothing to decide on a request or an invitation", async () => {
    const { container } = renderActions("requested", 4, "en", false);
    renderActions("invited", undefined, "en", false);
    renderActions("active", 2, "en", true);
    // The administrator's row is the control: its button is there.
    await waitFor(() => expect(names()).toEqual(["End registration"]));
    expect(within(container).queryAllByRole("button")).toEqual([]);
  });

  it("accepts the SOUL version the page showed", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/registered-bots/ivy/approval`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({});
        },
      ),
    );
    const user = userEvent.setup();
    renderActions("requested", 4);

    await user.click(await screen.findByRole("button", { name: "Accept bot" }));
    expect(screen.getByText(/SOUL version 4 as read here/)).toBeInTheDocument();
    await user.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Accept bot",
      }),
    );

    await waitFor(() => expect(sent).toEqual([{ soulVersion: 4 }]));
  });

  it("says a refused acceptance and stays open", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/registered-bots/ivy/approval`, () =>
        problem(409, "failed_precondition", "revised"),
      ),
    );
    const user = userEvent.setup();
    renderActions("requested", 4);

    await user.click(await screen.findByRole("button", { name: "Accept bot" }));
    await user.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Accept bot",
      }),
    );

    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.getByText("Accept this bot?")).toBeInTheDocument();
  });

  it("words the dialog in Korean with the version filled in", async () => {
    const user = userEvent.setup();
    renderActions("requested", 4, "ko");

    await user.click(await screen.findByRole("button", { name: "봇 수락" }));

    expect(screen.getByText(/SOUL 버전 4/)).toBeInTheDocument();
  });
});
