import type { Block } from "@garam/design/cowork/port/model.ts";

const plain = (html: string) =>
  new DOMParser().parseFromString(html, "text/html").body.textContent ?? "";

/** The words a page starts with, line by line, for its card. */
export function startOf(blocks: readonly Block[]): string {
  return blocks
    .filter((block) => block.type !== "hidden")
    .map((block) => plain(block.text))
    .filter(Boolean)
    .join("\n");
}
