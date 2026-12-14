import type { ExcalidrawElement } from "@excalidraw/excalidraw/element/types";

import type { MessageKey } from "@/lib/messages";

/**
 * A canvas node's body as the canvas editor reads and writes it
 * (ADR-0229, ADR-0285): the line `garam-canvas 1`, then for each page a
 * `# ` line holding `{"id","name"}` and its elements, one Excalidraw
 * element as JSON a line, in drawing order. An element keeps every field
 * Excalidraw gave it, so what the console saves the desktop reads back
 * whole, and a change to one element is a change to one line, which the
 * platform merges apart from a change to another. The platform checks
 * the same limits (`platform/internal/document/canvas.go`); they are
 * checked here first so the person drawing is told why before saving.
 */
const SIGNATURE = "garam-canvas 1";
const PAGE = "# ";
const ELEMENT_TYPES: readonly string[] = [
  "rectangle",
  "diamond",
  "ellipse",
  "arrow",
  "line",
  "freedraw",
  "text",
  "frame",
  "image",
];

export type CanvasPage = {
  id: string;
  name: string;
  elements: readonly ExcalidrawElement[];
};

let made = 0;

/** A page with an id that a page another editor adds does not repeat. */
export const newPage = (name: string): CanvasPage => ({
  id: `${Date.now().toString(36)}${(made++).toString(36)}${Math.random().toString(36).slice(2, 6)}`,
  name,
  elements: [],
});

/** The body of a canvas, its deleted elements left out. */
export function encodeCanvas(canvas: readonly CanvasPage[]): string {
  const lines = [SIGNATURE];
  for (const page of canvas) {
    lines.push(PAGE + JSON.stringify({ id: page.id, name: page.name }));
    for (const element of page.elements) {
      if (!element.isDeleted) lines.push(JSON.stringify(element));
    }
  }
  return lines.join("\n");
}

/** What the platform keeps a canvas within (ADR-0229). */
export const MAX_CANVAS_BYTES = 128 << 10;
export const MAX_CANVAS_PAGES = 32;
export const MAX_PAGE_ELEMENTS = 1000;
export const MAX_ELEMENT_BYTES = 16 << 10;
export const MAX_PAGE_NAME_CHARS = 200;
const MAX_TEXT_BYTES = 8 << 10;
const MAX_POINTS = 5000;
const MAX_COORDINATE = 1e7;
const MAX_STROKE_WIDTH = 100;
const MAX_FONT_SIZE = 1000;
const COLOR =
  /^(?:#[0-9a-fA-F]{3,8}|[a-zA-Z]{1,30}|(?:rgb|hsl)a?\([0-9 ,.%/]{1,60}\))$/;

const bytes = (s: string) => new TextEncoder().encode(s).length;

/** Why the platform would refuse a canvas, as a word and what fills it. */
export type CanvasProblem = {
  word: MessageKey;
  values?: Record<string, string | number>;
};

const problem = (
  word: MessageKey,
  values?: Record<string, string | number>,
): CanvasProblem => ({ word, values });

function elementProblem(e: ExcalidrawElement): CanvasProblem | undefined {
  const f = e as unknown as Record<string, unknown>;
  const far = (v: unknown) =>
    typeof v === "number" && (Number.isNaN(v) || Math.abs(v) > MAX_COORDINATE);
  if ([f.x, f.y, f.width, f.height].some(far))
    return problem("cowork.canvas.problem.position");
  const range = (v: unknown, max: number) =>
    typeof v === "number" && (v < 0 || v > max);
  if (range(f.strokeWidth, MAX_STROKE_WIDTH))
    return problem("cowork.canvas.problem.stroke", { max: MAX_STROKE_WIDTH });
  if (range(f.opacity, 100)) return problem("cowork.canvas.problem.opacity");
  if (range(f.fontSize, MAX_FONT_SIZE))
    return problem("cowork.canvas.problem.fontSize", { max: MAX_FONT_SIZE });
  if (Array.isArray(f.points)) {
    if (f.points.length > MAX_POINTS)
      return problem("cowork.canvas.problem.points", { max: MAX_POINTS });
    if (f.points.some((p) => Array.isArray(p) && (far(p[0]) || far(p[1]))))
      return problem("cowork.canvas.problem.point");
  }
  if (typeof f.text === "string" && bytes(f.text) > MAX_TEXT_BYTES)
    return problem("cowork.canvas.problem.text", { kib: MAX_TEXT_BYTES >> 10 });
  for (const c of [f.strokeColor, f.backgroundColor])
    if (typeof c === "string" && c !== "" && !COLOR.test(c))
      return problem("cowork.canvas.problem.color", { color: c });
  return undefined;
}

/** Why the platform would refuse the canvas, or nothing where it keeps it. */
export function canvasProblem(
  canvas: readonly CanvasPage[],
): CanvasProblem | undefined {
  if (canvas.length > MAX_CANVAS_PAGES)
    return problem("cowork.canvas.problem.pages", { max: MAX_CANVAS_PAGES });
  for (const page of canvas) {
    if ([...page.name].length > MAX_PAGE_NAME_CHARS)
      return problem("cowork.canvas.problem.pageName", {
        max: MAX_PAGE_NAME_CHARS,
      });
    const kept = page.elements.filter((e) => !e.isDeleted);
    if (kept.length > MAX_PAGE_ELEMENTS)
      return problem("cowork.canvas.problem.elements", {
        max: MAX_PAGE_ELEMENTS,
      });
    for (const e of kept) {
      const refused = elementProblem(e);
      if (refused) return refused;
    }
    if (kept.some((e) => bytes(JSON.stringify(e)) > MAX_ELEMENT_BYTES))
      return problem("cowork.canvas.problem.drawing", {
        kib: MAX_ELEMENT_BYTES >> 10,
      });
  }
  if (bytes(encodeCanvas(canvas)) > MAX_CANVAS_BYTES)
    return problem("cowork.canvas.problem.size", {
      kib: MAX_CANVAS_BYTES >> 10,
    });
  return undefined;
}

/** The pages of a canvas body; it throws for a line that is not one. */
function decodeCanvas(content: string): CanvasPage[] {
  if (bytes(content) > MAX_CANVAS_BYTES) throw new Error("over the size");
  const lines = content.split("\n");
  if (lines[0] !== SIGNATURE) throw new Error("not a canvas");
  const canvas: CanvasPage[] = [];
  const pageIds = new Set<string>();
  let elementIds = new Set<string>();
  lines.slice(1).forEach((line, i, rest) => {
    if (line.startsWith(PAGE)) {
      const { id, name } = JSON.parse(line.slice(PAGE.length)) as {
        id: unknown;
        name: unknown;
      };
      if (typeof id !== "string" || typeof name !== "string")
        throw new Error("a page has an id and a name");
      if (id === "" || pageIds.has(id)) throw new Error("a page id repeats");
      pageIds.add(id);
      elementIds = new Set();
      canvas.push({ id, name, elements: [] });
    } else if (line === "") {
      // Only the end of the body may be a line break.
      if (i !== rest.length - 1) throw new Error("a line is empty");
    } else {
      const page = canvas.at(-1);
      if (!page) throw new Error("an element comes before any page");
      if (bytes(line) > MAX_ELEMENT_BYTES) throw new Error("over the size");
      const element = JSON.parse(line) as ExcalidrawElement | null;
      if (
        typeof element !== "object" ||
        element === null ||
        Array.isArray(element) ||
        typeof element.id !== "string" ||
        element.id === ""
      )
        throw new Error("an element is an object with an id");
      if (!ELEMENT_TYPES.includes(element.type))
        throw new Error("an element has a type the platform keeps");
      if (elementIds.has(element.id)) throw new Error("an element repeats");
      elementIds.add(element.id);
      (page.elements as ExcalidrawElement[]).push(element);
    }
  });
  if (canvas.length === 0) throw new Error("a canvas has a page");
  // The platform counts every line, a deleted element too.
  const counted = canvas.map((p) => ({
    ...p,
    elements: p.elements.map((e) => ({ ...e, isDeleted: false })),
  }));
  if (canvasProblem(counted)) throw new Error("over a limit");
  return canvas;
}

/**
 * The pages to edit of a canvas body: one empty page where nothing is
 * drawn yet, and nothing where the body does not read as a canvas, so
 * it is shown as it is and never written over.
 */
export function canvasToEdit(content: string): CanvasPage[] | undefined {
  if (content === "") return [newPage("Page 1")];
  try {
    return decodeCanvas(content);
  } catch {
    return undefined;
  }
}
