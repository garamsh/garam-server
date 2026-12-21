import Link from "next/link";

import { LocalTime } from "@/components/local-time";
import {
  COWORK_STATUSES,
  type CoworkDrawer,
  type CoworkNode,
  type CoworkPerson,
} from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import type { Translate } from "@/lib/messages";

import { TYPE_ICON, coworkHref } from "../../../../_components/cowork/types";
import {
  dayOf,
  dueSaid,
  namer,
  scheduleSaid,
  statusSaid,
  sublineOf,
} from "./items";

/** How a drawer shows what it holds (mockup 14 screens 06 and 08). */
export type CoworkView = "cards" | "table" | "board" | "calendar";

const VIEWS = ["cards", "table", "board", "calendar"] as const;

/**
 * The view a query names, else the drawer's own (its list is the
 * cards), else cards.
 */
export function viewOf(
  query: string | undefined,
  drawer?: CoworkDrawer,
): CoworkView {
  const named = VIEWS.find((view) => view === query);
  if (named) return named;
  const own = drawer?.view;
  return own === "table" || own === "board" || own === "calendar"
    ? own
    : "cards";
}

/**
 * The four views, each a link that keeps the caller on the page, shown
 * only over something to view. The view chosen is marked as chosen and
 * not as the page, which the menu marks.
 */
export function ViewToggle({
  href,
  view,
  t,
}: {
  href: string;
  view: CoworkView;
  t: Translate;
}) {
  return (
    <nav
      aria-label={t("cowork.views")}
      className="flex rounded-lg bg-muted p-1 text-sm"
    >
      {VIEWS.map((candidate) => (
        <Link
          key={candidate}
          href={`${href}?view=${candidate}`}
          aria-current={view === candidate ? "true" : undefined}
          className="rounded-md px-3 py-1 text-muted-foreground outline-none pointer-coarse:py-2.5 focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=true]:bg-background aria-[current=true]:font-medium aria-[current=true]:text-foreground aria-[current=true]:shadow-sm"
        >
          {t(`cowork.${candidate}`)}
        </Link>
      ))}
    </nav>
  );
}

/** A property's value as words: a list joined, a tick as Yes. */
function said(value: unknown, t: Translate): string {
  if (value === undefined || value === null || value === false) return "";
  if (value === true) return t("cowork.checked");
  if (Array.isArray(value)) return value.map((v) => said(v, t)).join(", ");
  if (typeof value === "object") return "";
  return String(value);
}

type ItemColumn = {
  key: string;
  label: string;
  cell: (node: CoworkNode) => string;
};

/**
 * The columns a schedule's or a to-do's own fields add to a table that
 * holds one (mockup 14 screen 08).
 */
function itemColumns(
  nodes: readonly CoworkNode[],
  people: readonly CoworkPerson[],
  rooms: readonly CoworkNode[],
  t: Translate,
  locale: Locale,
  timeZone: string,
): ItemColumn[] {
  const name = namer(people, t);
  const columns: ItemColumn[] = [];
  if (nodes.some((node) => node.type === "schedule"))
    columns.push(
      {
        key: "time",
        label: t("cowork.column.time"),
        cell: (n) =>
          n.schedule ? scheduleSaid(n.schedule, locale, timeZone) : "",
      },
      {
        key: "attendees",
        label: t("cowork.column.attendees"),
        cell: (n) => (n.schedule?.attendees ?? []).map(name).join(", "),
      },
      {
        key: "room",
        label: t("cowork.column.room"),
        cell: (n) =>
          n.schedule?.room
            ? (rooms.find((r) => r.id === n.schedule?.room)?.name ?? "")
            : "",
      },
    );
  if (nodes.some((node) => node.type === "todo"))
    columns.push(
      {
        key: "assignee",
        label: t("cowork.column.assignee"),
        cell: (n) => (n.todo?.assignee ? name(n.todo.assignee) : ""),
      },
      {
        key: "status",
        label: t("cowork.column.status"),
        cell: (n) => (n.todo ? statusSaid(n.todo.status, t) : ""),
      },
      {
        key: "due",
        label: t("cowork.column.due"),
        cell: (n) => dueSaid(n.todo?.due, locale),
      },
    );
  return columns;
}

function NodeLink({
  org,
  node,
  subline,
}: {
  org: string;
  node: CoworkNode;
  subline: string;
}) {
  const Icon = TYPE_ICON[node.type];
  return (
    <Link
      href={coworkHref(org, node.id)}
      className="flex flex-col gap-1 rounded-lg border bg-background p-3 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <span className="flex items-center gap-2 font-medium">
        <Icon aria-hidden className="size-4 shrink-0" />
        {node.name}
      </span>
      {subline && (
        <span className="text-xs text-muted-foreground">{subline}</span>
      )}
    </Link>
  );
}

/**
 * What a drawer holds, as cards, as a table whose columns are the
 * fixed fields of its schedules and to-dos and the drawer's fields
 * between the title and when each last changed, as a board, or as a
 * calendar (ADR-0294).
 */
export function Children({
  org,
  nodes,
  drawer,
  view,
  people = [],
  rooms = [],
  t,
  locale,
  timeZone,
}: {
  org: string;
  nodes: readonly CoworkNode[];
  drawer?: CoworkDrawer;
  view: CoworkView;
  /** Who the schedules and to-dos name. */
  people?: readonly CoworkPerson[];
  /** The Cowork's nodes, which name a schedule's room. */
  rooms?: readonly CoworkNode[];
  t: Translate;
  locale: Locale;
  /** The reader's zone, which a schedule's time and day are read in. */
  timeZone: string;
}) {
  const subline = (node: CoworkNode) =>
    sublineOf(node, people, t, locale, timeZone);
  if (view === "cards") {
    return (
      <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {nodes.map((node) => {
          const Icon = TYPE_ICON[node.type];
          return (
            <li key={node.id}>
              <Link
                href={coworkHref(org, node.id)}
                className="flex h-full flex-col gap-4 rounded-xl border p-4 outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                <span className="flex size-9 items-center justify-center rounded-lg bg-muted">
                  <Icon aria-hidden className="size-5" />
                </span>
                <span className="flex flex-col gap-1">
                  <span className="font-medium">{node.name}</span>
                  {subline(node) && (
                    <span className="text-xs text-muted-foreground">
                      {subline(node)}
                    </span>
                  )}
                </span>
                <span className="sr-only">{t(`cowork.type.${node.type}`)}</span>
              </Link>
            </li>
          );
        })}
      </ul>
    );
  }
  if (view === "board") {
    // A column for each option of the drawer's first select field and
    // one for none; without one, the to-dos by status and the rest by
    // type.
    const select = drawer?.fields?.find((field) => field.kind === "select");
    const todos = nodes.filter((node) => node.type === "todo" && node.todo);
    const rest = nodes.filter((node) => !todos.includes(node));
    const columns = select
      ? [
          ...(select.options ?? []).map((option) => ({
            key: option,
            label: option,
            nodes: nodes.filter(
              (node) => node.properties[select.name] === option,
            ),
          })),
          {
            key: "",
            label: t("cowork.noValue"),
            nodes: nodes.filter(
              (node) =>
                !(select.options ?? []).includes(
                  String(node.properties[select.name] ?? ""),
                ),
            ),
          },
        ]
      : [
          ...(todos.length > 0
            ? COWORK_STATUSES.map((status) => ({
                key: `status-${status}`,
                label: statusSaid(status, t),
                nodes: todos.filter((node) => node.todo?.status === status),
              }))
            : []),
          ...[...new Set(rest.map((node) => node.type))].map((type) => ({
            key: type,
            label: t(`cowork.type.${type}`),
            nodes: rest.filter((node) => node.type === type),
          })),
        ];
    return (
      <div className="flex gap-3 overflow-x-auto">
        {columns
          .filter((column) => column.key !== "" || column.nodes.length > 0)
          .map((column) => (
            <section
              key={column.key}
              aria-label={column.label}
              className="flex w-60 shrink-0 flex-col gap-2 rounded-xl bg-muted/50 p-3"
            >
              <h2 className="text-xs font-medium text-muted-foreground">
                {column.label} · {column.nodes.length}
              </h2>
              {column.nodes.map((node) => (
                <NodeLink
                  key={node.id}
                  org={org}
                  node={node}
                  subline={subline(node)}
                />
              ))}
            </section>
          ))}
      </div>
    );
  }
  if (view === "calendar") {
    // By day, the earliest first, then what has none: a schedule's
    // start, a to-do's due date, else the drawer's first date field.
    const date = drawer?.fields?.find((field) => field.kind === "date");
    const day = (node: CoworkNode) => dayOf(node, timeZone, date?.name);
    const days = [...new Set(nodes.map(day))].sort((a, b) =>
      a === "" ? 1 : b === "" ? -1 : a.localeCompare(b),
    );
    const startOf = (node: CoworkNode) => node.schedule?.start ?? "";
    return (
      <ol aria-label={t("cowork.calendar")} className="flex flex-col gap-4">
        {days.map((one) => (
          <li key={one || "none"} className="flex gap-4">
            <h2 className="w-40 shrink-0 text-sm font-medium text-muted-foreground">
              {one
                ? new Intl.DateTimeFormat(locale, {
                    dateStyle: "full",
                    timeZone: "UTC",
                  }).format(new Date(`${one}T00:00:00Z`))
                : t("cowork.noDate")}
            </h2>
            <ul className="flex min-w-0 flex-1 flex-col gap-1">
              {nodes
                .filter((node) => day(node) === one)
                .sort((a, b) => startOf(a).localeCompare(startOf(b)))
                .map((node) => (
                  <li key={node.id}>
                    <NodeLink org={org} node={node} subline={subline(node)} />
                  </li>
                ))}
            </ul>
          </li>
        ))}
      </ol>
    );
  }
  const fields = drawer?.fields ?? [];
  const items = itemColumns(nodes, people, rooms, t, locale, timeZone);
  return (
    <div className="overflow-x-auto rounded-xl border">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b bg-muted/50 text-left text-muted-foreground">
            <th className="px-4 py-2 font-medium">
              {t("cowork.column.title")}
            </th>
            <th className="px-4 py-2 font-medium">{t("cowork.column.type")}</th>
            {items.map((column) => (
              <th key={column.key} className="px-4 py-2 font-medium">
                {column.label}
              </th>
            ))}
            {fields.map((field) => (
              <th key={field.name} className="px-4 py-2 font-medium">
                {field.name}
              </th>
            ))}
            <th className="px-4 py-2 font-medium">
              {t("cowork.column.changed")}
            </th>
          </tr>
        </thead>
        <tbody>
          {nodes.map((node) => (
            <tr key={node.id} className="border-b last:border-b-0">
              <td className="px-4 py-3">
                <Link
                  href={coworkHref(org, node.id)}
                  className="font-medium underline-offset-4 hover:underline"
                >
                  {node.name}
                </Link>
              </td>
              <td className="px-4 py-3">{t(`cowork.type.${node.type}`)}</td>
              {items.map((column) => (
                <td key={column.key} className="px-4 py-3">
                  {column.cell(node)}
                </td>
              ))}
              {fields.map((field) => (
                <td key={field.name} className="px-4 py-3">
                  {said(node.properties[field.name], t)}
                </td>
              ))}
              <td className="px-4 py-3">
                <LocalTime value={node.changedAt} locale={locale} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/**
 * The way to the next page of a drawer past one page of nodes, by the
 * token the page answered, and back to its first; nothing where the
 * drawer fits on one. `pageToken` is the token this page was read with.
 */
export function Pages({
  href,
  view,
  next,
  pageToken,
  t,
}: {
  href: string;
  view: CoworkView;
  next?: string;
  pageToken?: string;
  t: Translate;
}) {
  if (!next && !pageToken) return null;
  return (
    <p className="flex gap-4 text-sm">
      {next && (
        <Link
          href={`${href}?${new URLSearchParams({ view, page: next })}`}
          className="underline"
        >
          {t("cowork.more")}
        </Link>
      )}
      {pageToken && (
        <Link href={`${href}?view=${view}`} className="underline">
          {t("cowork.firstPage")}
        </Link>
      )}
    </p>
  );
}
