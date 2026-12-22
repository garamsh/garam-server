import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { CreateInstanceDialog } from "@/app/console/orgs/[org]/connectors/services/[app]/_components/create-instance-dialog";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { enter } from "@/testing/enter";
import { API_URL, fieldBot } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
}));

const INSTANCES = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`;

const CONNECTION = {
  url: "https://machine.garam.example",
  machineOrigin: "https://machine.garam.example",
  rootCertificate:
    "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n",
};

function answerCreate(connection?: typeof CONNECTION) {
  const bodies: unknown[] = [];
  server.use(
    http.post(INSTANCES, async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(
        {
          instance: fieldBot,
          registration: {
            registrationToken: "reg-token-once",
            expiresAt: "2026-11-03T09:00:00Z",
            ...(connection && { connection }),
          },
        },
        { status: 201 },
      );
    }),
  );
  return bodies;
}

async function open() {
  const user = userEvent.setup();
  render(
    <CreateInstanceDialog org="acme" installation="garam-bot-connector" />,
    { wrapper: TooltipProvider },
  );
  await user.click(
    await screen.findByRole("button", { name: "Create a cluster" }),
  );
  return { user, dialog: within(screen.getByRole("dialog")) };
}

describe("create cluster dialog", () => {
  it("asks a cluster's name alone where Clusters registers one", async () => {
    const bodies = answerCreate();
    const user = userEvent.setup();
    render(
      <CreateInstanceDialog
        org="acme"
        installation="garam-bot-connector"
        label="places.register"
        nameOnly
      />,
      { wrapper: TooltipProvider },
    );

    await user.click(
      await screen.findByRole("button", { name: "Register a bot cluster" }),
    );
    const dialog = within(
      screen.getByRole("dialog", { name: "Register a bot cluster" }),
    );
    const name = dialog.getByLabelText(/^Name/);
    expect(name).toHaveFocus();
    expect(name).toBeRequired();
    expect(dialog.queryByLabelText(/^Kind/)).not.toBeInTheDocument();
    expect(dialog.queryByLabelText(/^Description/)).not.toBeInTheDocument();

    await enter(user, name, "Field cluster");
    await user.click(dialog.getByRole("button", { name: "Create cluster" }));

    expect(
      await screen.findByRole("alertdialog", { name: "Registration token" }),
    ).toHaveTextContent("reg-token-once");
    expect(bodies).toEqual([{ name: "Field cluster" }]);
  });

  it("sends what was typed, the kind as typed, and shows the token once", async () => {
    const bodies = answerCreate();
    const { user, dialog } = await open();

    await enter(user, dialog.getByLabelText("Name"), "Field bot");
    await enter(user, dialog.getByLabelText(/^Kind/), "Any Text ✓");
    await user.click(dialog.getByRole("button", { name: "Create cluster" }));

    const reveal = await screen.findByRole("alertdialog", {
      name: "Registration token",
    });
    expect(reveal).toHaveTextContent("reg-token-once");
    expect(bodies).toEqual([{ name: "Field bot", kind: "Any Text ✓" }]);

    // Kept: the dialog closes, and the token is not on the page again.
    await user.click(within(reveal).getByRole("checkbox"));
    await user.click(within(reveal).getByRole("button", { name: "Done" }));
    expect(screen.queryByText("reg-token-once")).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("cannot be dismissed with Done before the token is kept", async () => {
    answerCreate();
    const { user, dialog } = await open();

    await user.click(dialog.getByRole("button", { name: "Create cluster" }));

    const reveal = await screen.findByRole("alertdialog", {
      name: "Registration token",
    });
    expect(within(reveal).getByRole("button", { name: "Done" })).toBeDisabled();
  });

  it("keeps garam's refusal in the dialog", async () => {
    server.use(
      http.post(INSTANCES, () =>
        problem(409, "failed_precondition", "a cluster already exists"),
      ),
    );
    const { user, dialog } = await open();

    await user.click(dialog.getByRole("button", { name: "Create cluster" }));

    expect(await dialog.findByText(/already exists/)).toBeInTheDocument();
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("shows where the connector reaches garam beside the token", async () => {
    answerCreate(CONNECTION);
    const { user, dialog } = await open();

    await user.click(dialog.getByRole("button", { name: "Create cluster" }));

    const reveal = await screen.findByRole("alertdialog", {
      name: "Registration token",
    });
    const connection = within(reveal).getByRole("region", {
      name: "Connection",
    });
    expect(connection).toHaveTextContent(CONNECTION.url);
    expect(connection).toHaveTextContent("BEGIN CERTIFICATE");
    expect(
      within(connection).getByRole("button", {
        name: "Copy root certificate",
      }),
    ).toBeInTheDocument();
  });

  it("says garam names no connection where it answers none", async () => {
    answerCreate();
    const { user, dialog } = await open();

    await user.click(dialog.getByRole("button", { name: "Create cluster" }));

    const reveal = await screen.findByRole("alertdialog", {
      name: "Registration token",
    });
    expect(
      within(reveal).queryByRole("region", { name: "Connection" }),
    ).not.toBeInTheDocument();
    expect(reveal).toHaveTextContent(
      "This garam names no connection URL or root certificate",
    );
  });
});
