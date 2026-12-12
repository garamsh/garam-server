/**
 * A canvas document's content (ADR-0229): a signature line, then for each
 * page a `# ` line holding `{"id","name"}` and the page's elements, one
 * JSON object a line. The platform only keeps a canvas that reads, so a
 * content that does not here is shown as unreadable, never as empty.
 */
export type CanvasElement = {
  id: string;
  type: string;
  x: number;
  y: number;
  width: number;
  height: number;
  angle: number;
  strokeColor: string;
  backgroundColor: string;
  strokeWidth: number;
  points: [number, number][];
  text: string;
  fontSize: number;
  isDeleted: boolean;
};

export type CanvasPage = {
  id: string;
  name: string;
  elements: CanvasElement[];
};

const SIGNATURE = "garam-canvas 1";
const COLOR =
  /^(?:#[0-9a-fA-F]{3,8}|[a-zA-Z]{1,30}|(?:rgb|hsl)a?\([0-9 ,.%/]{1,60}\))$/;

/** A colour the drawing may carry, else the fallback. */
export function safeColor(value: unknown, fallback: string): string {
  return typeof value === "string" && COLOR.test(value) ? value : fallback;
}

const number = (value: unknown, fallback = 0): number =>
  typeof value === "number" && Number.isFinite(value) ? value : fallback;

function element(line: string): CanvasElement | undefined {
  let raw: unknown;
  try {
    raw = JSON.parse(line);
  } catch {
    return undefined;
  }
  if (typeof raw !== "object" || raw === null) return undefined;
  const e = raw as Record<string, unknown>;
  if (typeof e.id !== "string" || typeof e.type !== "string") return undefined;
  const points = Array.isArray(e.points)
    ? e.points.flatMap((p): [number, number][] =>
        Array.isArray(p) && p.length >= 2 ? [[number(p[0]), number(p[1])]] : [],
      )
    : [];
  return {
    id: e.id,
    type: e.type,
    x: number(e.x),
    y: number(e.y),
    width: number(e.width),
    height: number(e.height),
    angle: number(e.angle),
    strokeColor: safeColor(e.strokeColor, "currentColor"),
    backgroundColor: safeColor(e.backgroundColor, "transparent"),
    strokeWidth: number(e.strokeWidth, 1),
    points,
    text: typeof e.text === "string" ? e.text : "",
    fontSize: number(e.fontSize, 20),
    isDeleted: e.isDeleted === true,
  };
}

/** The pages of a canvas, or undefined where the content is none. */
export function parseCanvas(content: string): CanvasPage[] | undefined {
  const lines = content.split("\n");
  if (lines[0] !== SIGNATURE) return undefined;
  const pages: CanvasPage[] = [];
  for (const line of lines.slice(1)) {
    if (line === "") continue;
    if (line.startsWith("# ")) {
      try {
        const head = JSON.parse(line.slice(2)) as Record<string, unknown>;
        if (typeof head.id !== "string") return undefined;
        pages.push({
          id: head.id,
          name: typeof head.name === "string" ? head.name : "",
          elements: [],
        });
      } catch {
        return undefined;
      }
      continue;
    }
    const page = pages.at(-1);
    const parsed = element(line);
    if (!page || !parsed) return undefined;
    page.elements.push(parsed);
  }
  return pages.length > 0 ? pages : undefined;
}

/** The box a page's live elements fill, with a margin. */
export function pageBounds(page: CanvasPage): {
  x: number;
  y: number;
  width: number;
  height: number;
} {
  const live = page.elements.filter((e) => !e.isDeleted);
  if (live.length === 0) return { x: 0, y: 0, width: 400, height: 200 };
  let x0 = Infinity;
  let y0 = Infinity;
  let x1 = -Infinity;
  let y1 = -Infinity;
  for (const e of live) {
    const xs = [e.x, e.x + e.width, ...e.points.map((p) => e.x + p[0])];
    const ys = [e.y, e.y + e.height, ...e.points.map((p) => e.y + p[1])];
    x0 = Math.min(x0, ...xs);
    x1 = Math.max(x1, ...xs);
    y0 = Math.min(y0, ...ys);
    y1 = Math.max(y1, ...ys);
  }
  const margin = 20;
  return {
    x: x0 - margin,
    y: y0 - margin,
    width: Math.max(x1 - x0, 1) + 2 * margin,
    height: Math.max(y1 - y0, 1) + 2 * margin,
  };
}
