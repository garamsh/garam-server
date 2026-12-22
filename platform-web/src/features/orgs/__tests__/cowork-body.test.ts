import { toMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import { describe, expect, it } from "vitest";

import { keepStarts, readBody } from "@/features/orgs/api/cowork-body";

const by = "grn:root/iam/user/alice";
const untitled = () => "";
const read = (markdown: string) => readBody(markdown, undefined, by, untitled);
const written = (blocks: ReturnType<typeof read>) =>
  toMarkdown(keepStarts(blocks, untitled), untitled);

describe("a page's markdown as the editor's lines", () => {
  it("keeps every line's id where a line is put in above it", () => {
    const first = read("# Plan\nalpha\nbeta");

    const next = readBody("# Plan\nnew\nalpha\nbeta", first, by, untitled);

    expect(next.map((b) => b.text)).toEqual(["Plan", "new", "alpha", "beta"]);
    expect([next[0]!.id, next[2]!.id, next[3]!.id]).toEqual(
      first.map((b) => b.id),
    );
    expect(first.map((b) => b.id)).not.toContain(next[1]!.id);
  });

  it("keeps a bot's comment where the line under it is deleted", () => {
    const [one, note, , three] = read("one\n<!-- bot note -->\ntwo\nthree");

    expect(written([one!, note!, three!])).toBe(
      "one\n<!-- bot note -->\nthree",
    );
  });

  it("keeps a numbered run starting where it started", () => {
    const [first, second, third] = read("3. one\n4. two\n5. three");

    expect(written([first!, third!])).toBe("3. one\n4. three");
    expect(written([{ ...first!, text: "edited" }, second!, third!])).toBe(
      "3. edited\n4. two\n5. three",
    );
  });
});
