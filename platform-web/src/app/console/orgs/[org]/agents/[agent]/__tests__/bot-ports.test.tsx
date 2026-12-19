import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BotPorts } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-ports";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const PORTS = `${API_URL}/v1/orgs/acme/bots/rev/workspaces/main/ports`;
const ADDRESS =
  "https://3000-0f8e2a8c1b4d4c3e9a7f5d6b8c9e0a1b.preview.garam.test/";

/** A workspace whose open ports the routes answer and change. */
function workspace(initial: number[]) {
  const open = new Set(initial);
  server.use(
    http.get(PORTS, () =>
      HttpResponse.json({
        ports: [...open]
          .sort((a, b) => a - b)
          .map((port) => ({
            port,
            url: ADDRESS.replace("3000", String(port)),
          })),
      }),
    ),
    http.put(`${PORTS}/:port`, ({ params }) => {
      open.add(Number(params.port));
      return HttpResponse.json({ port: Number(params.port) });
    }),
    http.delete(`${PORTS}/:port`, ({ params }) => {
      open.delete(Number(params.port));
      return new HttpResponse(null, { status: 204 });
    }),
    http.post(`${PORTS}/:port/preview`, ({ params }) =>
      HttpResponse.json({
        url: `${ADDRESS.replace("3000", String(params.port))}.garam-preview-session?code=one-time`,
      }),
    ),
  );
  return open;
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("bot ports", () => {
  it("lists the one reported workspace's ports, opens and closes one", async () => {
    const open = workspace([3000]);
    const user = userEvent.setup();
    render(<BotPorts org="acme" bot="rev" workspaces={["main"]} />);

    const list = await screen.findByRole("list");
    expect(within(list).getByText("3000")).toBeDefined();
    expect(within(list).getByText(ADDRESS)).toBeDefined();

    await user.type(screen.getByRole("spinbutton", { name: "Port" }), "5173");
    await user.click(screen.getByRole("button", { name: "Open port" }));
    await waitFor(() => expect(screen.getByText("5173")).toBeDefined());
    expect(open.has(5173)).toBe(true);

    const row = screen.getByText("3000").closest("li");
    expect(row).not.toBeNull();
    await user.click(within(row!).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByText("3000")).toBeNull());
    expect(open.has(3000)).toBe(false);
  });

  it("opens the preview's one-time address in a new tab", async () => {
    workspace([3000]);
    const tab = {
      opener: {} as unknown,
      location: { href: "" },
      close: vi.fn(),
    };
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const user = userEvent.setup();
    render(<BotPorts org="acme" bot="rev" workspaces={["main"]} />);

    await user.click(
      await screen.findByRole("button", { name: "Open preview" }),
    );
    await waitFor(() =>
      expect(tab.location.href).toBe(
        `${ADDRESS}.garam-preview-session?code=one-time`,
      ),
    );
    expect(tab.opener).toBeNull();
  });

  it("says a garam that serves no preview", async () => {
    workspace([3000]);
    server.use(
      http.post(`${PORTS}/:port/preview`, () =>
        HttpResponse.json(
          {
            type: "about:blank",
            title: "Conflict",
            status: 409,
            kind: "failed_precondition",
            reason: "preview_unconfigured",
          },
          { status: 409 },
        ),
      ),
    );
    const tab = {
      opener: {} as unknown,
      location: { href: "" },
      close: vi.fn(),
    };
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const user = userEvent.setup();
    render(<BotPorts org="acme" bot="rev" workspaces={["main"]} />);

    await user.click(
      await screen.findByRole("button", { name: "Open preview" }),
    );
    expect((await screen.findByRole("alert")).textContent).toBe(
      "This garam serves no preview.",
    );
    expect(tab.close).toHaveBeenCalled();
  });

  it("asks for a workspace's name where none was reported", async () => {
    workspace([]);
    const user = userEvent.setup();
    render(<BotPorts org="acme" bot="rev" workspaces={[]} />);

    expect(screen.queryByRole("list")).toBeNull();
    await user.type(screen.getByRole("textbox", { name: "Workspace" }), "main");
    await user.click(screen.getByRole("button", { name: "Show ports" }));
    expect(
      await screen.findByText("No port is open in this workspace."),
    ).toBeDefined();
  });

  it("says a cluster with no live channel cannot be reached", async () => {
    server.use(
      http.get(PORTS, () =>
        HttpResponse.json(
          {
            type: "about:blank",
            title: "Service Unavailable",
            status: 503,
            kind: "unavailable",
            reason: "bot_not_connected",
          },
          { status: 503 },
        ),
      ),
    );
    render(<BotPorts org="acme" bot="rev" workspaces={["main"]} />);

    expect((await screen.findByRole("alert")).textContent).toContain(
      "cannot be reached now",
    );
  });
});
