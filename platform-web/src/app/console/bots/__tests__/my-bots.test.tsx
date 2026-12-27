import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { MyBots } from "../_components/my-bots";

// What a delete sent, one entry for each.
const sent = vi.hoisted(() => [] as Record<string, string>[]);
vi.mock("@/features/orgs/actions", () => ({
  deletePersonalBot: async (_state: unknown, form: FormData) => {
    sent.push(Object.fromEntries(form) as Record<string, string>);
    return { status: "done" };
  },
}));

// What /reads/my-bots answers; none where it is not read.
let answered: unknown;
beforeEach(() => {
  answered = null;
  sent.length = 0;
  window.history.replaceState(null, "", "/console/bots");
  vi.useFakeTimers();
  vi.stubGlobal("fetch", async () => Response.json(answered));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const createdAt = "2026-12-01T00:00:00Z";

const cells = (name: string) =>
  Array.from(screen.getByText(name).closest("tr")!.cells).map(
    (cell) => cell.textContent,
  );

test("a bot of one's own says how it is and which PC it is of", () => {
  render(
    <MyBots
      download="https://garam.test/download"
      bots={[
        {
          grn: "grn:root/iam/bot/1",
          name: "loa",
          createdAt,
          status: "online",
          displayName: "Loa",
          pcName: "desk",
        },
        {
          grn: "grn:root/iam/bot/2",
          name: "rex",
          createdAt,
          status: "online",
          switchedOffAt: createdAt,
        },
      ]}
    />,
  );
  expect(cells("Loa")).toEqual(["Loa", "Online", "desk", ""]);
  expect(cells("rex")).toEqual(["rex", "Switched off", "", ""]);
});

test("the AI is said by its model, or as the engine's own", () => {
  const bot = (name: string, ai?: { engine: string; model?: string }) => ({
    grn: `grn:root/iam/bot/${name}`,
    name,
    createdAt,
    ai,
  });
  render(
    <MyBots
      download="https://garam.test/download"
      bots={[
        bot("loa", { engine: "claude-code", model: "claude-opus-5-6" }),
        bot("rex", { engine: "codex" }),
        bot("old"),
      ]}
    />,
  );
  expect(cells("loa")[2]).toBe("Claude Opus 5.6");
  expect(cells("rex")[2]).toBe("Codex’s own");
  expect(cells("old")[2]).toBe("");
});

const loa = {
  grn: "grn:root/iam/bot/1",
  name: "loa",
  createdAt,
  status: "online" as const,
};
const after = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

test("a state is read again while the screen is open", async () => {
  answered = [loa];
  render(<MyBots download="https://garam.test/download" bots={[loa]} />);
  answered = [{ ...loa, status: "offline" }];

  await after(30_000);

  expect(cells("loa")[1]).toBe("Offline");
});

test("a state not read again for 90 seconds is no longer said", async () => {
  render(<MyBots download="https://garam.test/download" bots={[loa]} />);

  await after(60_000);
  expect(cells("loa")[1]).toBe("Online");
  await after(30_000);
  expect(cells("loa")[1]).toBe("");
});

test("the count and the empty screen follow the list read again", async () => {
  answered = [loa];
  render(<MyBots download="https://garam.test/download" bots={[]} />);
  expect(screen.queryByRole("table")).toBeNull();

  await after(30_000);
  expect(screen.getByRole("heading", { level: 1 }).textContent).toMatch(/1$/);

  answered = [];
  await after(30_000);
  expect(screen.queryByRole("table")).toBeNull();
});

test("a hidden tab reads nothing and comes back saying nothing old", async () => {
  const seen = vi.spyOn(document, "visibilityState", "get");
  const read = vi.fn(() => new Promise<Response>(() => {}));
  vi.stubGlobal("fetch", read);
  seen.mockReturnValue("hidden");
  render(<MyBots download="https://garam.test/download" bots={[loa]} />);

  await after(120_000);
  expect(read).not.toHaveBeenCalled();

  seen.mockReturnValue("visible");
  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"));
  });
  expect(read).toHaveBeenCalled();
  expect(cells("loa")[1]).toBe("");
  seen.mockRestore();
});

// Two bots of one name, of PCs of one name.
const twins = [
  { ...loa, grn: "grn:root/iam/bot/pb-1", pc: "pc-a", pcName: "desk" },
  {
    ...loa,
    grn: "grn:root/iam/bot/pb-2",
    createdAt: "2026-12-02T03:04:05Z",
    pc: "pc-b",
    pcName: "desk",
  },
];
const registered = (at: string) =>
  new Intl.DateTimeFormat("en", {
    dateStyle: "long",
    timeStyle: "medium",
  }).format(new Date(at));

async function confirmDelete() {
  const dialog = screen.getByRole("alertdialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));
  await after(0);
}

test("a row's menu deletes that bot and no other", async () => {
  render(<MyBots download="https://garam.test/download" bots={twins} />);
  const [, second] = screen.getAllByRole("button", { name: "Actions for loa" });
  fireEvent.keyDown(second!, { key: "Enter" });
  fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));

  // The question says which of the two it is, and what stays behind.
  const dialog = screen.getByRole("alertdialog");
  expect(dialog.textContent).toContain("loa");
  expect(dialog.textContent).toContain("desk");
  expect(dialog.textContent).toContain(registered(twins[1]!.createdAt));
  expect(dialog.textContent).toContain(
    "It is registered again when the app on that PC starts again.",
  );
  expect(sent).toEqual([]);
  await confirmDelete();

  expect(sent).toEqual([{ bot: "pb-2", pc: "pc-b" }]);
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(screen.getAllByRole("button", { name: "loa" })).toHaveLength(1);
  expect(screen.getByRole("heading", { level: 1 }).textContent).toMatch(/1$/);
});

test("a profile is named by the address and deletes its bot", async () => {
  render(<MyBots download="https://garam.test/download" bots={twins} />);
  fireEvent.click(screen.getAllByRole("button", { name: "loa" })[0]!);
  await after(0);
  expect(window.location.search).toBe("?bot=pb-1");

  const profile = screen.getByRole("complementary");
  fireEvent.click(within(profile).getByRole("button", { name: "Delete" }));
  await confirmDelete();

  expect(sent).toEqual([{ bot: "pb-1", pc: "pc-a" }]);
  expect(screen.queryByRole("complementary")).toBeNull();
  // Closing goes back over the step opening it added.
  await after(10);
  expect(window.location.search).toBe("");
});

test("an address that names a bot opens its profile", () => {
  window.history.replaceState(null, "", "/console/bots?bot=pb-2");
  render(<MyBots download="https://garam.test/download" bots={twins} />);
  expect(screen.getByRole("complementary").textContent).toContain("desk");
});

test("a bot is drawn in the look its owner chose", () => {
  const bot = { grn: "grn:root/iam/bot/1", name: "loa", createdAt };
  const pictures = (look?: { color: "rose"; head: "cap" }) => {
    const { container, unmount } = render(
      <MyBots
        download="https://garam.test/download"
        bots={[{ ...bot, look }]}
      />,
    );
    const drawn = Array.from(container.querySelectorAll("tbody img"), (img) =>
      img.getAttribute("src"),
    );
    unmount();
    return drawn;
  };
  const chosen = pictures({ color: "rose", head: "cap" });
  expect(chosen).toEqual([
    expect.stringContaining("rose"),
    expect.stringContaining("cap"),
  ]);
  expect(pictures()).not.toEqual(chosen);
});

test("with no bot of one's own the screen leads to the app", () => {
  render(<MyBots download="https://garam.test/download" bots={[]} />);
  expect(screen.getByText("No bots of your own yet")).toBeTruthy();
  expect(
    screen.getByRole("link", { name: "Download the app" }).getAttribute("href"),
  ).toBe("https://garam.test/download");
});
