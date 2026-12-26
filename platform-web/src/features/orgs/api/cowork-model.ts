import type {
  Block,
  Kind,
  Page,
  PropDef,
  Span,
  Value,
  Version,
  ViewType,
} from "@garam/design/cowork/port/model.ts";
import type { components } from "@garam/platform-sdk-ts/api";

type Schemas = components["schemas"];
export type WirePage = Schemas["CoworkPage"];
export type WireVersion = Schemas["CoworkPageVersion"];
export type WireSheet = Schemas["CoworkSheet"];

/** A time of day as a date value of the screens writes it. */
const LOCAL = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/;

function parts(at: number, timeZone: string) {
  const format = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
  const found = Object.fromEntries(
    format.formatToParts(at).map((p) => [p.type, p.value]),
  );
  return `${found.year}-${found.month}-${found.day}T${found.hour}:${found.minute}`;
}

/** An instant the server holds, as the person's zone reads it. */
function localTime(value: string, timeZone: string): string {
  const at = Date.parse(value);
  // A day is the same day in every zone.
  return value.includes("T") && !Number.isNaN(at) ? parts(at, timeZone) : value;
}

/** A time the person wrote in their zone, as an RFC 3339 instant. */
export function wireTime(value: string, timeZone: string): string {
  if (!LOCAL.test(value)) return value;
  const asUtc = Date.parse(`${value}:00Z`);
  const offset = (at: number) => Date.parse(`${parts(at, timeZone)}:00Z`) - at;
  // Read twice, so a change of offset between the two instants is
  // taken from the one that results.
  const first = asUtc - offset(asUtc);
  return new Date(asUtc - offset(first)).toISOString().replace(/\.000Z$/, "Z");
}

const isSpan = (v: unknown): v is Span =>
  typeof v === "object" && v !== null && "start" in v;

/** The values the screens draw. */
export function readValues(
  wire: Record<string, unknown>,
  timeZone: string,
): Record<string, Value> {
  const out: Record<string, Value> = {};
  for (const [id, value] of Object.entries(wire)) {
    if (
      typeof value === "string" ||
      typeof value === "number" ||
      typeof value === "boolean"
    ) {
      out[id] = value;
    } else if (Array.isArray(value)) {
      out[id] = value.filter((v): v is string => typeof v === "string");
    } else if (isSpan(value)) {
      out[id] = {
        start: localTime(value.start, timeZone),
        ...(value.end && { end: localTime(value.end, timeZone) }),
      };
    }
  }
  return out;
}

export function writeValue(value: Value | null, timeZone: string): unknown {
  if (!isSpan(value)) return value;
  return {
    start: wireTime(value.start, timeZone),
    ...(value.end && { end: wireTime(value.end, timeZone) }),
  };
}

const KINDS: ReadonlySet<string> = new Set<Kind>([
  "text",
  "number",
  "checkbox",
  "date",
  "person",
  "people",
  "status",
  "select",
  "relation",
]);

export function readProps(
  sheet: WireSheet,
  list: "properties" | "ownProperties" = "properties",
): PropDef[] {
  return (sheet[list] ?? []).flatMap((p) =>
    !p.id
      ? []
      : [
          {
            id: p.id,
            name: p.name,
            kind: KINDS.has(p.kind) ? (p.kind as Kind) : "unknown",
            ...(p.options && {
              options: p.options.map((o) => ({ id: o.id, name: o.name })),
            }),
          },
        ],
  );
}

/** The first view of a sheet nobody has written (garam lib/cowork). */
export const UNTOUCHED_VIEW = "table";

/**
 * A page of the server in the screens' shape. `order` is its place
 * among its siblings, which only a list of them can say.
 */
export function readPage(
  wire: WirePage,
  body: Block[] | undefined,
  order: number,
  timeZone: string,
): Page {
  const view = wire.sheet.views[0];
  const layout: ViewType = view?.layout ?? "list";
  return {
    id: wire.id,
    version: wire.version,
    parent: wire.parent ?? null,
    title: wire.title,
    // The one reserved page the screens draw, under their own word.
    ...(wire.reserved === "skills" && { reserved: "skills" as const }),
    blocks: body ?? [],
    values: readValues(wire.properties, timeZone),
    valueBy: {},
    sheet: readProps(wire.sheet),
    // A server that keeps a page's own definitions always answers the
    // list.
    ...(wire.sheet.ownProperties && {
      own: readProps(wire.sheet, "ownProperties"),
    }),
    view: layout,
    // Every page is answered with a sheet, an untouched table first; a
    // view somebody put on the page stands before it.
    collection: view !== undefined && view.id !== UNTOUCHED_VIEW,
    group: view?.groupBy,
    dateProp: view?.dateBy,
    order,
    // A drawer is a page at the top whose sheet is marked (ADR-0388).
    drawer: wire.kind === "page" && !wire.parent && wire.sheet.drawer === true,
    ...(wire.file && {
      file: { type: wire.file.mediaType, size: wire.file.bytes },
    }),
    by: wire.editor,
    at: Date.parse(wire.changedAt),
    ...(wire.trashedAt && { trashed: true }),
    ...(wire.commentsState && { commentsState: wire.commentsState }),
    shared: wire.shared ?? false,
  };
}

/** Siblings in the server's order, each with its place. */
export function inOrder(pages: WirePage[]): [WirePage, number][] {
  const sorted = [...pages].sort((a, b) =>
    a.position < b.position ? -1 : a.position > b.position ? 1 : 0,
  );
  return sorted.map((page, at) => [page, at]);
}

export function readVersion(
  wire: WireVersion,
  body: Block[],
  timeZone: string,
): Version {
  return {
    at: Date.parse(wire.at),
    by: wire.editor,
    authors: wire.authors,
    tag: wire.name,
    title: wire.title,
    blocks: body,
    values: readValues(wire.properties, timeZone),
  };
}

/**
 * The pages of a list by ID, each at its place among its siblings. A
 * list leaves bodies out.
 */
export function readTree(
  wires: WirePage[],
  timeZone: string,
): Record<string, Page> {
  return Object.fromEntries(
    inOrder(wires).map(([wire, at]) => [
      wire.id,
      readPage(wire, undefined, at, timeZone),
    ]),
  );
}

/** The properties every page has without a sheet (ADR-0356). */
export const BUILTINS = [
  { id: "status", kind: "status" },
  { id: "assignee", kind: "person" },
  { id: "due", kind: "date" },
  { id: "when", kind: "date" },
] as const satisfies readonly { id: string; kind: Kind }[];
export type Builtin = (typeof BUILTINS)[number]["id"];

export const isBuiltin = (id: string): id is Builtin =>
  BUILTINS.some((b) => b.id === id);

/**
 * A sheet as a screen lists it: the built-in properties `shown` asks
 * for, named by the reader's words, ahead of the sheet's own.
 */
export function withBuiltins(
  sheet: PropDef[],
  shown: (id: Builtin) => boolean,
  name: (id: Builtin) => string,
): PropDef[] {
  return [
    ...BUILTINS.filter((b) => shown(b.id)).map((b) => ({
      ...b,
      name: name(b.id),
      builtin: true,
    })),
    ...sheet,
  ];
}
