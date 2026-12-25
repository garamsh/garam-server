import { describe, expect, it } from "vitest";

import { coworkPage } from "@/testing/mocks/cowork";

import { PageListParser } from "../cowork-page-shapes";

describe("a list of pages", () => {
  it("is read where a page is reserved for what this console does not know", () => {
    const pages = [
      coworkPage({ id: "p-plan", title: "Plan" }),
      coworkPage({
        id: "p-skills",
        title: "Skills",
        reserved: "skills" as "memory",
      }),
    ];

    const read = PageListParser.parse({ pages });

    expect(read.pages.map((page) => page.id)).toEqual(["p-plan", "p-skills"]);
  });
});
