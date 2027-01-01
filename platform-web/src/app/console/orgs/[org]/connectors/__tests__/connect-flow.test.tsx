import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { sayConnectEnd } from "@/app/console/orgs/[org]/connectors/_components/connect-result";
import { ConnectDialog } from "@/app/console/orgs/[org]/connectors/_components/connections";
import { SayConnectEnd } from "@/app/console/orgs/[org]/connectors/_components/say-connect-end";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const refresh = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", async (original) => ({
  ...(await original<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh }),
}));

const provider = {
  id: "tracker",
  displayName: "Tracker",
  scopes: [],
  hosts: [],
};

const CONSENT = "https://tracker.example/consent";

const beside = {
  opener: {} as unknown,
  location: { href: "" },
  close: vi.fn(),
};
const open = vi.fn<typeof window.open>(() => beside as unknown as Window);

beforeEach(() => {
  vi.stubGlobal("open", open);
  open.mockClear();
  refresh.mockClear();
  beside.location.href = "";
  beside.close.mockClear();
  server.use(
    http.post(`${API_URL}/v1/orgs/acme/connections`, () =>
      HttpResponse.json({ authorizationUrl: CONSENT }),
    ),
  );
});

async function connect() {
  render(
    <LocaleProvider locale="en">
      <ConnectDialog org="acme" provider={provider} />
    </LocaleProvider>,
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Connect Tracker" }),
  );
  await userEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Connect",
    }),
  );
  await screen.findByText("Waiting for Tracker");
}

const end = (result: "connected" | "denied", name = "tracker", org = "acme") =>
  act(async () => {
    sayConnectEnd({ org, name, result });
    await new Promise((done) => setTimeout(done, 20));
  });

describe("connecting a service", () => {
  it("opens the consent page in a tab with no way back and waits", async () => {
    await connect();

    expect(open).toHaveBeenCalledWith("", "_blank");
    expect(beside.opener).toBeNull();
    expect(beside.location.href).toBe(CONSENT);
    await userEvent.click(
      screen.getByRole("button", { name: "Open Tracker again" }),
    );
    expect(open).toHaveBeenLastCalledWith(CONSENT, "_blank");
  });

  it("closes and reads the page again once the other tab says it connected", async () => {
    await connect();

    // Another connection's end, and another organization's, are not ours.
    await end("connected", "other");
    await end("connected", "tracker", "elsewhere");
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(refresh).not.toHaveBeenCalled();

    await end("connected");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(refresh).toHaveBeenCalled();
  });

  it("says a refusal and asks again", async () => {
    await connect();

    await end("denied");

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Tracker did not allow access, so nothing was connected.",
    );
    expect(within(dialog).queryByRole("button", { name: "Cancel" })).toBeNull();
    beside.location.href = "";
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Try again" }),
    );
    await screen.findByText("Waiting for Tracker");
    expect(beside.location.href).toBe(CONSENT);
  });

  it("closes the tab it opened where garam refuses", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/connections`, () =>
        HttpResponse.json({ error: "no" }, { status: 409 }),
      ),
    );
    render(
      <LocaleProvider locale="en">
        <ConnectDialog org="acme" provider={provider} />
      </LocaleProvider>,
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Connect Tracker" }),
    );
    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Connect",
      }),
    );

    await screen.findByRole("alert");
    expect(beside.close).toHaveBeenCalled();
    expect(beside.location.href).toBe("");
  });

  it("tells the waiting tab how its connect ended", async () => {
    await connect();

    render(<SayConnectEnd org="acme" name="tracker" result="connected" />);

    await waitFor(() => expect(refresh).toHaveBeenCalled());
  });
});
