import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Children } from "@/app/console/orgs/[org]/cowork/_components/children";
import {
  dayOf,
  scheduleSaid,
} from "@/app/console/orgs/[org]/cowork/_components/items";
import type { CoworkNode } from "@/features/orgs";
import { translator } from "@/lib/messages";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh() {} }) }));

const t = translator("en");

// 14:00 to 15:00 in Seoul, which is 05:00 to 06:00 UTC.
const SCHEDULE = {
  start: "2026-12-23T05:00:00Z",
  end: "2026-12-23T06:00:00Z",
  attendees: [],
};

const meeting = (start: string): CoworkNode =>
  ({
    id: `n-${start}`,
    path: `Launch ${start}`,
    parent: "",
    name: `Launch ${start}`,
    type: "schedule",
    properties: {},
    author: "a",
    editor: "a",
    version: 1,
    size: 0,
    createdAt: start,
    changedAt: start,
    schedule: { start, attendees: [] },
  }) as CoworkNode;

describe("a schedule's time in the reader's zone", () => {
  it("is said where the reader is, not in UTC", () => {
    expect(scheduleSaid(SCHEDULE, "en", "Asia/Seoul")).toMatch(
      /14:00 – 15:00$/,
    );
    // The control: the same instant in UTC is the hour the bug showed.
    expect(scheduleSaid(SCHEDULE, "en", "UTC")).toMatch(/05:00 – 06:00$/);
  });

  it("stands on the day it starts where the reader is", () => {
    // 23:30 UTC on the 22nd is 08:30 on the 23rd in Seoul.
    const late = meeting("2026-12-22T23:30:00Z");
    expect(dayOf(late, "Asia/Seoul")).toBe("2026-12-23");
    expect(dayOf(late, "UTC")).toBe("2026-12-22");
  });

  it("files a calendar's schedule under the reader's day", () => {
    render(
      <Children
        org="acme"
        nodes={[meeting("2026-12-22T23:30:00Z")]}
        view="calendar"
        t={t}
        locale="en"
        timeZone="Asia/Seoul"
      />,
    );

    expect(
      screen.getByRole("heading", { name: "Wednesday, December 23, 2026" }),
    ).toBeVisible();
    expect(screen.getByText(/08:30/)).toBeVisible();
  });
});
