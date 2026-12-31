import { existsSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import {
  EFFECTIVE_DATE,
  PRIVACY_EDITIONS,
  PRIVACY_EFFECTIVE_DATE,
} from "@/app/_components/legal-dates";
import { isDay } from "@/app/_components/legal-edition";

describe("effective date of the legal pages", () => {
  // Fails until the day is chosen, so that the pages are not released
  // without one.
  it.each([
    ["EFFECTIVE_DATE", EFFECTIVE_DATE],
    ["PRIVACY_EFFECTIVE_DATE", PRIVACY_EFFECTIVE_DATE],
  ])("has %s set to a day", (name, day) => {
    expect(isDay(day), `set ${name} in app/_components/legal-dates.ts`).toBe(
      true,
    );
  });

  it("takes only a day of the calendar", () => {
    expect(isDay("2030-03-08")).toBe(true);
    for (const value of ["", "YYYY-MM-DD", "2030-02-30", "2030-3-8"]) {
      expect(isDay(value), value).toBe(false);
    }
  });
});

describe("published privacy pages", () => {
  const privacy = join(import.meta.dirname, "..", "privacy");

  it("keeps every day that was published, the oldest first", () => {
    expect(PRIVACY_EDITIONS.slice(0, 2)).toEqual(["2026-12-21", "2027-01-04"]);
    expect(PRIVACY_EDITIONS).toEqual([...PRIVACY_EDITIONS].sort());
    expect(PRIVACY_EDITIONS.at(-1)).toBe(PRIVACY_EFFECTIVE_DATE);
  });

  it("has a page in both languages for each one before the previous", () => {
    for (const day of PRIVACY_EDITIONS.slice(0, -2)) {
      for (const page of [`${day}/page.tsx`, `ko/${day}/page.tsx`]) {
        expect(existsSync(join(privacy, page)), page).toBe(true);
      }
    }
  });
});
