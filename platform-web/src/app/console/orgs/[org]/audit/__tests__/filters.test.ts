import { describe, expect, it } from "vitest";

import {
  addressOf,
  queryOf,
  readFilters,
} from "@/app/console/orgs/[org]/audit/_components/filters";

const now = Date.parse("2026-05-10T12:00:00Z");

describe("the access log's filters", () => {
  it("counts chosen days as the reader's, to the end of the last", () => {
    const filters = readFilters({ from: "2026-05-01", to: "2026-05-02" });

    expect(queryOf(filters, "Asia/Seoul", now)).toEqual({
      from: "2026-04-30T15:00:00.000Z",
      to: "2026-05-02T15:00:00.000Z",
    });
  });

  it("keeps a day's start across a change of clocks", () => {
    const filters = readFilters({ from: "2026-03-08", to: "2026-03-08" });

    expect(queryOf(filters, "America/New_York", now)).toEqual({
      from: "2026-03-08T05:00:00.000Z",
      to: "2026-03-09T04:00:00.000Z",
    });
  });

  it("finds a day's start where the clocks changed that morning", () => {
    const filters = readFilters({ from: "2026-04-05" });

    expect(queryOf(filters, "Australia/Sydney", now)).toEqual({
      from: "2026-04-04T13:00:00.000Z",
    });
  });

  it("puts two days given backwards in order", () => {
    const { from, to } = readFilters({ from: "2026-05-02", to: "2026-05-01" });

    expect([from, to]).toEqual(["2026-05-01", "2026-05-02"]);
  });

  it("asks for garam's apps as connectors", () => {
    expect(queryOf(readFilters({ kind: "connectors" }), "UTC", now)).toEqual({
      kind: ["connectors", "apps"],
    });
  });

  it("asks from a named period's days ago", () => {
    expect(queryOf(readFilters({ days: "1" }), "UTC", now)).toEqual({
      from: "2026-05-09T12:00:00.000Z",
    });
  });

  it("leaves out what an address cannot mean", () => {
    const filters = readFilters({
      days: "5",
      result: "maybe",
      whoKind: "cat",
      who: "alice",
      from: "soon",
    });

    expect(addressOf(filters)).toBe("");
  });

  it("takes no more people than garam does", () => {
    const who = Array.from({ length: 25 }, (_, i) => `grn:root/iam/user/${i}`);

    expect(readFilters({ who: who.join(",") }).who).toHaveLength(20);
  });
});
