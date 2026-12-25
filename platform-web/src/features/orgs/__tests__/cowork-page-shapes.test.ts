import { describe, expect, it } from "vitest";

import { PageListParser } from "@/features/orgs/api/cowork-page-shapes";

describe("the parser of a list of pages", () => {
  it("keeps that the list is not all there is", () => {
    expect(PageListParser.parse({ pages: [], partial: true })).toEqual({
      pages: [],
      partial: true,
    });
  });
});
