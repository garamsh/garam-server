import { block as newBlock } from "@garam/design/cowork/editor/blocks.ts";
import {
  fromMarkdown,
  toMarkdown,
} from "@garam/design/cowork/editor/markdown.ts";
import type { Block } from "@garam/design/cowork/port/model.ts";

/**
 * A page's markdown body as the shared editor's lines, with each line's
 * source kept beside it. The body carries no line IDs, and the screens
 * merge two writers' changes and compare versions by ID, so the IDs are
 * held here across reads: a line that reads the same keeps its block, a
 * line changed in place keeps its ID, and a line nobody changed is
 * written back exactly as it was read.
 */
export type Body = {
  lines: { block: Block; source: string; before: string[] }[];
  /** Lines after the last block that the editor draws nothing for. */
  after: string[];
};

/** A line the editor's parser drops: it is carried, not lost. */
const HIDDEN = /^<!-- bot .*-->$/;

function parseLine(source: string, by: string): Block {
  return fromMarkdown(source, by)[0]!;
}

/** The indices of a longest common run of two lists of strings. */
function commonLines(a: string[], b: string[]): [number, number][] {
  const length = Array.from({ length: a.length + 1 }, () =>
    new Array<number>(b.length + 1).fill(0),
  );
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      length[i]![j] =
        a[i] === b[j]
          ? length[i + 1]![j + 1]! + 1
          : Math.max(length[i + 1]![j]!, length[i]![j + 1]!);
    }
  }
  const found: [number, number][] = [];
  for (let i = 0, j = 0; i < a.length && j < b.length;) {
    if (a[i] === b[j]) found.push([i++, j++]);
    else if (length[i + 1]![j]! >= length[i]![j + 1]!) i++;
    else j++;
  }
  return found;
}

/** Reads a body, keeping the IDs of the lines `held` already had. */
export function readBody(markdown: string, held: Body | undefined, by: string) {
  const sources: string[] = [];
  const before: string[][] = [];
  let hidden: string[] = [];
  for (const line of markdown === "" ? [""] : markdown.split("\n")) {
    if (HIDDEN.test(line)) {
      hidden.push(line);
      continue;
    }
    sources.push(line);
    before.push(hidden);
    hidden = [];
  }
  const old = held?.lines ?? [];
  const same = commonLines(
    old.map((l) => l.source),
    sources,
  );
  const blocks = new Array<Block | undefined>(sources.length);
  let i = 0;
  let j = 0;
  // Between two lines that stayed, the changed ones keep their IDs in
  // order.
  for (const [a, b] of [...same, [old.length, sources.length] as const]) {
    for (let k = 0; j + k < b; k++) {
      const made = parseLine(sources[j + k]!, by);
      const was = i + k < a ? old[i + k]!.block : undefined;
      blocks[j + k] = was ? { ...made, id: was.id } : made;
    }
    if (a < old.length) blocks[b] = old[a]!.block;
    i = a + 1;
    j = b + 1;
  }
  return {
    lines: sources.map((source, k) => ({
      block: blocks[k] ?? newBlock("p", by),
      source,
      before: before[k]!,
    })),
    after: hidden,
  } satisfies Body;
}

export function blocksOf(body: Body): Block[] {
  return body.lines.map((l) => l.block);
}

const words = (b: Block) =>
  JSON.stringify([b.type, b.text, b.checked ?? false, b.ref, b.rows, b.bot]);

/** For each numbered line held, the number its run began at. */
function runStarts(held: Body | undefined) {
  const starts = new Map<string, number>();
  let start: number | undefined;
  for (const { block, source } of held?.lines ?? []) {
    if (block.type !== "number") {
      start = undefined;
      continue;
    }
    start ??= Number(/^\d+/.exec(source.trimStart())?.[0] ?? 1);
    starts.set(block.id, start);
  }
  return starts;
}

/** Where the run beginning at `at` counts from: as it did before. */
function startOf(blocks: Block[], at: number, starts: Map<string, number>) {
  for (let i = at; i < blocks.length && blocks[i]!.type === "number"; i++) {
    const start = starts.get(blocks[i]!.id);
    if (start !== undefined) return start;
  }
  return 1;
}

/**
 * The body the person's lines make: what `held` read is written back as
 * it was where a line says the same, and a changed or new line is
 * written from the block.
 */
export function writeBody(
  blocks: Block[],
  held: Body | undefined,
  titleOf: (id: string) => string,
): { markdown: string; body: Body } {
  const known = new Map(held?.lines.map((l) => [l.block.id, l]));
  const starts = runStarts(held);
  // What the editor draws nothing for stays where it was: it goes to
  // the next line that stayed, not away with a line that was deleted.
  const present = new Set(blocks.map((b) => b.id));
  const hidden = new Map<string, string[]>();
  let carried: string[] = [];
  for (const line of held?.lines ?? []) {
    if (present.has(line.block.id)) {
      hidden.set(line.block.id, [...carried, ...line.before]);
      carried = [];
    } else {
      carried.push(...line.before);
    }
  }
  let number = 0;
  const lines = blocks.map((block, at) => {
    if (block.type !== "number") number = 0;
    else if (number > 0) number++;
    else number = startOf(blocks, at, starts);
    const was = known.get(block.id);
    let source =
      was && words(was.block) === words(block)
        ? was.source
        : toMarkdown([block], titleOf);
    // A changed or moved numbered line takes its place in the run.
    if (block.type === "number") {
      source = source.replace(/^\d+(?=[.)]\s)/, String(number));
    }
    return { block, source, before: hidden.get(block.id) ?? [] };
  });
  const body: Body = { lines, after: [...carried, ...(held?.after ?? [])] };
  const markdown = [
    ...lines.flatMap((l) => [...l.before, l.source]),
    ...body.after,
  ].join("\n");
  return { markdown, body };
}
