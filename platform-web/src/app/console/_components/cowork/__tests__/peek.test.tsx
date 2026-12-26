import { describe, expect, it } from "vitest";

import { startOf } from "@/app/console/_components/cowork/peek";

describe("the start of a page's words", () => {
  it("leaves out its marks, its empty lines and its hidden lines", () => {
    const blocks = [
      { id: "a", type: "p" as const, by: "u", text: "<b>Ask</b> the supplier" },
      { id: "b", type: "p" as const, by: "u", text: "" },
      { id: "c", type: "hidden" as const, by: "u", text: "kept out" },
      { id: "d", type: "p" as const, by: "u", text: "by Friday" },
    ];

    expect(startOf(blocks)).toBe("Ask the supplier\nby Friday");
  });
});
