import { describe, expect, it } from "vitest";

import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { translator } from "@/lib/messages";

const now = "2026-12-22T01:00:00Z";
const day = (at: string, timeZone = "Asia/Seoul", locale: "en" | "ko" = "en") =>
  dayName(at, { now, timeZone, locale, t: translator(locale) });

describe("a chat's times", () => {
  it("reads the day and the clock in the zone it is given", () => {
    const at = "2026-12-21T15:05:00Z";
    expect([dayOf(at, "UTC"), clockOf(at, "UTC")]).toEqual([
      "2026-12-21",
      "15:05",
    ]);
    expect([dayOf(at, "Asia/Seoul"), clockOf(at, "Asia/Seoul")]).toEqual([
      "2026-12-22",
      "00:05",
    ]);
  });

  it("names today and yesterday by the reader's days, not by hours", () => {
    expect(day("2026-12-21T15:05:00Z")).toBe("Today");
    expect(day("2026-12-21T14:55:00Z")).toBe("Yesterday");
    expect(day("2026-12-21T14:55:00Z", "Asia/Seoul", "ko")).toBe("어제");
  });

  it("gives another day its date, with the year where it is another", () => {
    expect(day("2026-12-16T05:00:00Z")).toBe("Dec 16");
    expect(day("2025-12-16T05:00:00Z")).toBe("Dec 16, 2025");
  });
});
