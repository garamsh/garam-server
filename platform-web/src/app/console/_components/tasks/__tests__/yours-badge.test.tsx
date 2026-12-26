import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { useYoursCount } from "../yours-badge";

const { listMyTasks } = vi.hoisted(() => ({
  listMyTasks: vi.fn(async () => ({
    ok: true,
    value: { counts: { yours: 2 } },
  })),
}));

vi.mock("@/features/orgs/actions", async (original) => ({
  ...(await original<typeof import("@/features/orgs/actions")>()),
  listMyTasks,
}));
vi.mock("../../seats/seat-letters", () => ({
  seatLetters: async () => [],
  applicationsReader: () => async () => ({ list: [] }),
}));
vi.mock("next/navigation", () => ({ usePathname: () => "/console" }));

function Badge() {
  return <p>{useYoursCount()}</p>;
}

describe("the number beside the Inbox", () => {
  it("is read once as the menu is drawn", async () => {
    render(<Badge />);

    expect(await screen.findByText("2")).toBeInTheDocument();
    expect(listMyTasks).toHaveBeenCalledTimes(1);
  });
});
