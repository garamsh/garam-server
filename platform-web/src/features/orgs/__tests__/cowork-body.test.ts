import { describe, expect, it } from "vitest";

import { blocksOf, readBody, writeBody } from "@/features/orgs/api/cowork-body";

const by = "grn:root/iam/user/alice";
const untitled = () => "";

describe("a page's markdown as the editor's lines", () => {
  it("keeps every line's id across a read where another line changed", () => {
    const first = readBody("# Plan\n\nalpha\nbeta", undefined, by);
    const next = readBody("# Plan\n\nalpha, edited\nbeta\ngamma", first, by);

    const [a, b] = [blocksOf(first), blocksOf(next)];
    expect(b.map((block) => block.text)).toEqual([
      "Plan",
      "",
      "alpha, edited",
      "beta",
      "gamma",
    ]);
    expect(b.slice(0, 4).map((block) => block.id)).toEqual(
      a.map((block) => block.id),
    );
    expect(a.map((block) => block.id)).not.toContain(b[4]!.id);
  });

  it("writes an untouched line as it was read and carries a bot's comment", () => {
    const source = "* starred bullet\n<!-- bot note -->\nlast";
    const held = readBody(source, undefined, by);

    expect(writeBody(blocksOf(held), held, untitled).markdown).toBe(source);
  });

  it("renumbers a numbered run a line was taken out of", () => {
    const held = readBody("1. one\n2. two\n3. three", undefined, by);
    const [first, , third] = blocksOf(held);

    expect(writeBody([first!, third!], held, untitled).markdown).toBe(
      "1. one\n2. three",
    );
  });
});
