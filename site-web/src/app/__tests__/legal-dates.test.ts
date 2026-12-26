import { describe, expect, it } from "vitest";

import { EFFECTIVE_DATE } from "@/app/_components/legal-dates";
import { isDay } from "@/app/_components/legal-edition";

describe("effective date of the legal pages", () => {
  // Fails until the day is chosen, so that the pages are not released
  // without one.
  it("is set to a day", () => {
    expect(
      isDay(EFFECTIVE_DATE),
      "set EFFECTIVE_DATE in app/_components/legal-dates.ts",
    ).toBe(true);
  });

  it("takes only a day of the calendar", () => {
    expect(isDay("2030-03-08")).toBe(true);
    for (const value of ["", "YYYY-MM-DD", "2030-02-30", "2030-3-8"]) {
      expect(isDay(value), value).toBe(false);
    }
  });
});
