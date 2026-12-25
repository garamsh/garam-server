import { render, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ConnectionDetails } from "@/app/console/orgs/[org]/connectors/_components/connections";
import { startConnection } from "@/features/orgs/actions";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

// `revalidatePath` needs a request scope the test does not run in, and
// a redirect is what the action ends in, so it is caught as a throw.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const tracker = {
  id: "tracker",
  displayName: "Issue tracker",
  scopes: [],
  hosts: ["api.tracker.example"],
};

const bots = [
  { grn: "grn:root/iam/bot/acme/b1", name: "triage" },
  { grn: "grn:root/iam/bot/acme/b2", name: "release" },
];

const connection = {
  name: "eng-tracker",
  provider: "tracker",
  scopes: [],
  connectedBy: "grn:root/iam/user/sam",
  connectedAt: "2026-12-13T09:00:00Z",
  status: "connected" as const,
  allowList: { allBots: false, bots: [] },
};

function form(data: Record<string, string>) {
  const body = new FormData();
  for (const [key, value] of Object.entries(data)) body.set(key, value);
  return body;
}

describe("app connections", () => {
  it("saves the bots ticked as the connection's allow list", async () => {
    const sent: unknown[] = [];
    server.use(
      http.put(
        `${API_URL}/v1/orgs/acme/connections/eng-tracker/allow-list`,
        async ({ request }) => {
          const body = (await request.json()) as {
            allBots: boolean;
            bots: string[];
          };
          sent.push(body);
          return HttpResponse.json({ ...connection, allowList: body });
        },
      ),
    );
    const user = userEvent.setup();
    const { container } = render(
      <ConnectionDetails
        org="acme"
        connectedBy="Sam"
        locale="en"
        connection={connection}
        provider={tracker}
        bots={bots}
        canWrite={true}
      />,
    );
    const view = within(container);
    await user.click(view.getByRole("checkbox", { name: "release" }));
    await user.click(view.getByRole("button", { name: "Save" }));
    expect(await view.findByRole("status")).toHaveTextContent("Saved.");

    await user.click(
      view.getByRole("radio", { name: "Every bot of the organization" }),
    );
    expect(view.queryByRole("checkbox")).toBeNull();
    await user.click(view.getByRole("button", { name: "Save" }));

    await vi.waitFor(() => expect(sent).toHaveLength(2));
    expect(sent).toEqual([
      { allBots: false, bots: ["grn:root/iam/bot/acme/b2"] },
      { allBots: true, bots: [] },
    ]);
  });

  it("leaves the bots unoffered where garam did not answer them", () => {
    const { container } = render(
      <ConnectionDetails
        org="acme"
        connectedBy="Sam"
        locale="en"
        connection={connection}
        provider={tracker}
        bots={undefined}
        canWrite={true}
      />,
    );
    expect(within(container).queryByRole("radio")).toBeNull();
    expect(container).toHaveTextContent(
      "garam could not read the organization's bots",
    );
  });

  it("starts connecting and sends the browser to the app's consent page", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/connections`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({
          authorizationUrl:
            "https://tracker.example/authorize?client_id=c&state=s",
        });
      }),
    );

    await expect(
      startConnection(
        { status: "idle" },
        form({ org: "acme", name: "eng-tracker", provider: "tracker" }),
      ),
    ).rejects.toThrow(
      "NEXT_REDIRECT:https://tracker.example/authorize?client_id=c&state=s",
    );
    expect(sent).toEqual([{ name: "eng-tracker", provider: "tracker" }]);
  });

  it("follows no consent page that is not https, and sends no name the API refuses", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/connections`, () =>
        HttpResponse.json({ authorizationUrl: "javascript:alert(1)" }),
      ),
    );

    expect(
      await startConnection(
        { status: "idle" },
        form({ org: "acme", name: "eng-tracker", provider: "tracker" }),
      ),
    ).toMatchObject({ status: "error" });
    expect(
      await startConnection(
        { status: "idle" },
        form({ org: "acme", name: "Eng Tracker", provider: "tracker" }),
      ),
    ).toEqual({ status: "invalid" });
  });
});
