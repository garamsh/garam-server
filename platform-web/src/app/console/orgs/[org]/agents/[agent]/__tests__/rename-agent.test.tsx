import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { BotMenu } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-menu";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
import { enter } from "@/testing/enter";
import { API_URL, reportedAgent } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const ONE = `${API_URL}/orgs/acme/agents/1c3d5e7f90a2b4c6`;

/** Renders the bot's menu and opens its rename dialog. */
async function openRename(user: ReturnType<typeof userEvent.setup>) {
  render(
    <BotMenu
      org="acme"
      agent="1c3d5e7f90a2b4c6"
      botName="Sherlock"
      name="Sherlock"
      renameDenied={null}
      move={{ reason: "Nothing runs it yet." }}
    />,
  );
  await user.click(
    screen.getByRole("button", { name: "More actions for Sherlock" }),
  );
  await user.click(screen.getByRole("menuitem", { name: "Rename…" }));
  return within(screen.getByRole("alertdialog", { name: "Rename Sherlock" }));
}

describe("renaming a bot", () => {
  it("keeps the attempted name through a refusal and saves it trimmed on retry", async () => {
    let refusing = true;
    const posted: unknown[] = [];
    server.use(
      http.patch(ONE, async ({ request }) => {
        posted.push(await request.json());
        if (refusing) {
          return HttpResponse.json(
            { kind: "permission_denied", message: "permission denied" },
            { status: 403 },
          );
        }
        return HttpResponse.json({ ...reportedAgent, name: "Watson" });
      }),
    );
    const user = userEvent.setup();
    const form = await openRename(user);
    const name = form.getByLabelText("Name");

    await user.clear(name);
    await enter(user, name, "  Watson ");
    await user.click(form.getByRole("button", { name: "Save name" }));

    // The refusal stays in the dialog, beside the name as typed.
    expect(await form.findByRole("alert")).toHaveTextContent(
      REFUSAL_COPY.permissionDenied,
    );
    expect(name).toHaveValue("  Watson ");

    // The control: accepted, the same name is saved and said to be.
    refusing = false;
    await user.click(form.getByRole("button", { name: "Save name" }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      "Renamed to Watson.",
    );
    // Accepted, the dialog closes.
    expect(screen.queryByRole("alertdialog")).toBeNull();
    // Both attempts carried the name trimmed, as garam stores it.
    expect(posted).toEqual([{ name: "Watson" }, { name: "Watson" }]);
  });

  it("clears the name when the field is left empty", async () => {
    const posted: unknown[] = [];
    server.use(
      http.patch(ONE, async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json(reportedAgent);
      }),
    );
    const user = userEvent.setup();
    const form = await openRename(user);

    await user.clear(form.getByLabelText("Name"));
    await user.click(form.getByRole("button", { name: "Save name" }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      "Name cleared.",
    );
    expect(posted).toEqual([{ name: null }]);
  });
});
