import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { MyBots } from "../_components/my-bots";

// What /reads/my-bots answers; none where it is not read.
let answered: unknown;
beforeEach(() => {
  answered = null;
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
  render(<MyBots bots={[loa]} />);
  answered = [{ ...loa, status: "offline" }];

  await after(30_000);

  expect(cells("loa")[1]).toBe("Offline");
});

test("a state not read again for 90 seconds is no longer said", async () => {
  render(<MyBots bots={[loa]} />);

  await after(60_000);
  expect(cells("loa")[1]).toBe("Online");
  await after(30_000);
  expect(cells("loa")[1]).toBe("");
});

test("the count and the empty screen follow the list read again", async () => {
  answered = [loa];
  render(<MyBots bots={[]} />);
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
  render(<MyBots bots={[loa]} />);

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
