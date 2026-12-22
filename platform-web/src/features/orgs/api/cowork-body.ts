import {
  rereadMarkdown,
  toMarkdown,
} from "@garam/design/cowork/editor/markdown.ts";
import type { Block } from "@garam/design/cowork/port/model.ts";

/**
 * A page's markdown body as the shared editor's lines. The body carries
 * no line IDs, so the lines read before are held and a body read again
 * is paired with them by what each says, which keeps the IDs the
 * screens merge and compare by.
 */
export function readBody(
  markdown: string,
  held: Block[] | undefined,
  by: string,
  titleOf: (id: string) => string,
): Block[] {
  return rereadMarkdown(markdown, held ?? [], titleOf, by);
}

const NUMBER = /^\d+(?=[.)]\s)/;

/**
 * The lines with each numbered run that started past 1 still counting
 * from there. The library writes a changed or moved line of a run as
 * counted from 1, so those are spelled here.
 */
export function keepStarts(
  blocks: Block[],
  titleOf: (id: string) => string,
): Block[] {
  let place = 0;
  let start = 1;
  return blocks.map((block, at) => {
    place = block.type === "number" ? place + 1 : 0;
    if (place === 0) return block;
    if (place === 1) start = startOf(blocks, at);
    if (start === 1) return block;
    const written = toMarkdown(
      [{ ...block, source: block.source && { ...block.source, place: 1 } }],
      titleOf,
    );
    const markdown = written.replace(NUMBER, String(start + place - 1));
    return { ...block, source: { markdown, place } };
  });
}

/** Where the run beginning at `at` counted from when it was read. */
function startOf(blocks: Block[], at: number): number {
  for (let i = at; i < blocks.length && blocks[i]!.type === "number"; i++) {
    const { source } = blocks[i]!;
    const number = source && NUMBER.exec(source.markdown)?.[0];
    if (number) return Math.max(1, Number(number) - source.place + 1);
  }
  return 1;
}
