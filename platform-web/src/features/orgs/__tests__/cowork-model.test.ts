import { describe, expect, it } from "vitest";

import {
  readTree,
  readValues,
  writeValue,
} from "@/features/orgs/api/cowork-model";
import { coworkPage } from "@/testing/mocks/cowork";

describe("a date value in the reader's zone", () => {
  // 14:00 to 15:00 in Seoul, which is 05:00 to 06:00 UTC.
  const wire = { start: "2026-12-23T05:00:00Z", end: "2026-12-23T06:00:00Z" };
  const local = { start: "2026-12-23T14:00", end: "2026-12-23T15:00" };

  it("is read where the reader is and written back as the same instant", () => {
    expect(readValues({ when: wire }, "Asia/Seoul")).toEqual({ when: local });
    expect(writeValue(local, "Asia/Seoul")).toEqual(wire);
  });

  it("stands on the day it starts where the reader is", () => {
    // 23:30 UTC on the 22nd is 08:30 on the 23rd in Seoul.
    const late = { when: { start: "2026-12-22T23:30:00Z" } };

    expect(readValues(late, "Asia/Seoul")).toEqual({
      when: { start: "2026-12-23T08:30" },
    });
  });

  it("keeps a whole day the same day in every zone", () => {
    const due = { start: "2026-12-23" };

    expect(readValues({ due }, "America/Los_Angeles")).toEqual({ due });
    expect(writeValue(due, "America/Los_Angeles")).toEqual(due);
  });

  it("takes the offset in force on the day, across a change of clocks", () => {
    // New York is at UTC-4 from 2026-03-08 and at UTC-5 before it.
    expect(
      writeValue({ start: "2026-03-07T12:00" }, "America/New_York"),
    ).toEqual({ start: "2026-03-07T17:00:00Z" });
    expect(
      writeValue({ start: "2026-03-09T12:00" }, "America/New_York"),
    ).toEqual({ start: "2026-03-09T16:00:00Z" });
  });
});

describe("a folder", () => {
  it("is one under another page as it is at the top", () => {
    const sheet = { folder: true, properties: [], views: [] };
    const tree = readTree(
      [
        coworkPage({ id: "p-top", title: "Product", sheet }),
        coworkPage({ id: "p-in", title: "Design", parent: "p-top", sheet }),
      ],
      "UTC",
    );

    expect([tree["p-top"].folder, tree["p-in"].folder]).toEqual([true, true]);
  });
});
