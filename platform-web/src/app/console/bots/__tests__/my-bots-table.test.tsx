import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { MyBotsTable } from "../_components/my-bots-table";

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
    <MyBotsTable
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
  expect(cells("Loa")).toEqual(["Loa", "Online", "desk"]);
  expect(cells("rex")).toEqual(["rex", "Switched off", ""]);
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
  render(<MyBotsTable bots={[loa]} />);
  answered = [{ ...loa, status: "offline" }];

  await after(30_000);

  expect(cells("loa")[1]).toBe("Offline");
});

test("a state not read again for 90 seconds is no longer said", async () => {
  render(<MyBotsTable bots={[loa]} />);

  await after(60_000);
  expect(cells("loa")[1]).toBe("Online");
  await after(30_000);
  expect(cells("loa")[1]).toBe("");
});
