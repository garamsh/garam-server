import type { AccessLogKind, AccessLogQuery } from "@/features/orgs";

// The log's filters as the page's address says them, and as garam is
// asked them (ADR-0473 decision 13).

/** The kinds the Event filter offers, in the order it lists them. */
export const KINDS = [
  "members",
  "teams",
  "projects",
  "rules",
  "seats",
  "bots",
  "opened",
  "skills",
  "connectors",
  "clusters",
  "products",
  "organization",
  "mail",
] as const satisfies readonly AccessLogKind[];

/** The kinds of which only refusals are recorded. */
export const DENIED_KINDS = [
  "documents",
  "tasks",
  "chat",
] as const satisfies readonly AccessLogKind[];

/** The periods offered by name, in days. A week is the one unsaid. */
export const PERIODS = [1, 7, 30, 90] as const;
export type Period = (typeof PERIODS)[number];

/** How many people and bots garam takes at once. */
export const MOST_WHO = 20;

export type Filters = {
  q: string;
  whoKind?: "person" | "bot";
  who: string[];
  kind: AccessLogKind[];
  result?: "allowed" | "denied";
  days: Period;
  /** Chosen days, YYYY-MM-DD in the reader's zone. */
  from?: string;
  to?: string;
  automatic: boolean;
};

export const NONE: Filters = {
  q: "",
  who: [],
  kind: [],
  days: 7,
  automatic: false,
};

type Search = Record<string, string | string[] | undefined>;

const DAY = /^\d{4}-\d{2}-\d{2}$/;

const day = (value: string | undefined) =>
  value && DAY.test(value) && !Number.isNaN(Date.parse(value))
    ? value
    : undefined;

/** The filters an address says. A value it cannot mean is left out. */
export function readFilters(search: Search): Filters {
  const one = (name: string) => {
    const value = search[name];
    return Array.isArray(value) ? value[0] : value;
  };
  const list = (name: string) => (one(name) ?? "").split(",").filter(Boolean);
  const all: readonly string[] = [...KINDS, ...DENIED_KINDS];
  const whoKind = one("whoKind");
  const result = one("result");
  let from = day(one("from"));
  let to = day(one("to"));
  if (from && to && from > to) [from, to] = [to, from];
  const days = PERIODS.find((each) => String(each) === one("days"));
  return {
    q: one("q") ?? "",
    whoKind: whoKind === "person" || whoKind === "bot" ? whoKind : undefined,
    who: list("who")
      .filter((grn) => grn.startsWith("grn:"))
      .slice(0, MOST_WHO),
    kind: list("kind").filter((kind) => all.includes(kind)) as AccessLogKind[],
    result: result === "allowed" || result === "denied" ? result : undefined,
    days: from || to ? 7 : (days ?? 7),
    from,
    to,
    automatic: one("automatic") === "1",
  };
}

/** The address's query that says `filters`, without its `?`. */
export function addressOf(filters: Filters): string {
  const query = new URLSearchParams();
  const set = (name: string, value: string | undefined) => {
    if (value) query.set(name, value);
  };
  set("q", filters.q);
  set("whoKind", filters.whoKind);
  set("who", filters.who.join(","));
  set("kind", filters.kind.join(","));
  set("result", filters.result);
  set("days", filters.days === 7 ? undefined : String(filters.days));
  set("from", filters.from);
  set("to", filters.to);
  set("automatic", filters.automatic ? "1" : undefined);
  return query.toString();
}

/** Whether any filter narrows the week's list. */
export function narrowed(filters: Filters): boolean {
  return addressOf({ ...filters, automatic: false }) !== "";
}

// The instant a day begins in `timeZone`.
function startOfDay(value: string, timeZone: string, add = 0): number {
  const [year = 0, month = 1, date = 1] = value.split("-").map(Number);
  const wall = Date.UTC(year, month - 1, date + add);
  const format = new Intl.DateTimeFormat("en-US", {
    timeZone,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
  const offset = (instant: number) => {
    const part = Object.fromEntries(
      format.formatToParts(instant).map((each) => [each.type, each.value]),
    );
    return (
      Date.UTC(
        Number(part.year),
        Number(part.month) - 1,
        Number(part.day),
        Number(part.hour),
        Number(part.minute),
        Number(part.second),
      ) - instant
    );
  };
  // Twice, for a day whose offset differs from the first guess's.
  const first = wall - offset(wall);
  return wall - offset(first);
}

/**
 * What garam is asked for `filters`. The instants are worked out once,
 * since the pages after the first have to ask the same again.
 */
export function queryOf(
  filters: Filters,
  timeZone: string,
  now: number,
): AccessLogQuery {
  const at = (instant: number) => new Date(instant).toISOString();
  const { q, whoKind, who, kind, result, days, from, to } = filters;
  return {
    ...(who.length > 0 && { who }),
    ...(whoKind && { whoKind }),
    // What garam calls an app the console calls a connector
    // (ADR-0387), so the one choice asks for both.
    ...(kind.length > 0 && {
      kind: kind.flatMap((each) =>
        each === "connectors" ? [each, "apps" as const] : [each],
      ),
    }),
    ...(result && { result }),
    // garam takes no search shorter than two characters.
    ...([...q.trim()].length >= 2 && { q: q.trim() }),
    ...(filters.automatic && { automatic: true }),
    ...(from && { from: at(startOfDay(from, timeZone)) }),
    // `to` is the first instant left out, so the day after the last.
    ...(to && { to: at(startOfDay(to, timeZone, 1)) }),
    ...(!from && !to && days !== 7 && { from: at(now - days * 86_400_000) }),
  };
}
