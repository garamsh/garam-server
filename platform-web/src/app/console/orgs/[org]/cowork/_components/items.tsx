import { Calendar, SquareCheck } from "lucide-react";
import Link from "next/link";
import { cn } from "@garam/design/lib/utils";

import type {
  CoworkNode,
  CoworkPerson,
  CoworkSchedule,
  CoworkTodoStatus,
} from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import type { Translate } from "@/lib/messages";

import { coworkHref } from "../../../../_components/cowork/types";

// A schedule's and a to-do's own fields (ADR-0294) as the pages show
// them: the home's 내 일정 · 내 할 일, a drawer's columns and a node's
// summary.

/** Names who an ID is: You for the caller, else their name or the ID. */
export function namer(people: readonly CoworkPerson[], t: Translate) {
  return (id: string) => {
    const one = people.find((p) => p.id === id);
    if (one?.you) return t("cowork.you");
    return one?.name || id;
  };
}

/** A to-do's status in words. */
export const statusSaid = (status: CoworkTodoStatus, t: Translate) =>
  t(`cowork.status.${status}`);

/**
 * A schedule's time: its day and start, and its end where it has one,
 * in the reader's zone (`readTimeZone`), as the desktop shows them.
 */
export function scheduleSaid(
  s: CoworkSchedule,
  locale: Locale,
  timeZone: string,
) {
  const start = new Intl.DateTimeFormat(locale, {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  }).format(new Date(s.start));
  if (!s.end) return start;
  const end = new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  }).format(new Date(s.end));
  return `${start} – ${end}`;
}

/** A due date, YYYY-MM-DD, as a day. */
export function dueSaid(due: string | undefined, locale: Locale) {
  if (!due) return "";
  return new Intl.DateTimeFormat(locale, {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(new Date(`${due}T00:00:00Z`));
}

/**
 * The day a node stands on in a calendar, YYYY-MM-DD; empty for none. A
 * schedule stands on the day it starts in the reader's zone.
 */
export function dayOf(node: CoworkNode, timeZone: string, dateField?: string) {
  if (node.type === "schedule" && node.schedule)
    // en-CA writes a day as YYYY-MM-DD.
    return new Intl.DateTimeFormat("en-CA", {
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      timeZone,
    }).format(new Date(node.schedule.start));
  if (node.type === "todo" && node.todo?.due) return node.todo.due;
  const value = dateField ? node.properties[dateField] : undefined;
  return typeof value === "string" ? value.slice(0, 10) : "";
}

/** What a card says under a schedule's or a to-do's name. */
export function sublineOf(
  node: CoworkNode,
  people: readonly CoworkPerson[],
  t: Translate,
  locale: Locale,
  timeZone: string,
) {
  if (node.type === "schedule" && node.schedule)
    return scheduleSaid(node.schedule, locale, timeZone);
  if (node.type === "todo" && node.todo) {
    const name = namer(people, t);
    return [
      statusSaid(node.todo.status, t),
      node.todo.assignee ? name(node.todo.assignee) : "",
      dueSaid(node.todo.due, locale),
    ]
      .filter(Boolean)
      .join(" · ");
  }
  return "";
}

/**
 * The home's two cards (mockup 14 screen 03): the caller's schedules by
 * start and their to-dos by due date, from the whole Cowork, three of
 * each. A list the server refused or never answered is said.
 */
export function AgendaCards({
  org,
  schedule,
  todos,
  people,
  t,
  locale,
  timeZone,
}: {
  org: string;
  schedule: readonly CoworkNode[] | null;
  todos: readonly CoworkNode[] | null;
  people: readonly CoworkPerson[];
  t: Translate;
  locale: Locale;
  /** The reader's zone, which a schedule's time is shown in. */
  timeZone: string;
}) {
  const name = namer(people, t);
  const card = (
    title: string,
    Icon: typeof Calendar,
    rows: readonly CoworkNode[] | null,
    when: (n: CoworkNode) => string,
    aside: (n: CoworkNode) => string,
  ) =>
    // An empty agenda is left out rather than said; one garam could not
    // read is said.
    rows !== null && rows.length === 0 ? null : (
      <section
        key={title}
        aria-label={title}
        className="flex flex-col gap-2 rounded-xl border p-4"
      >
        <h2 className="flex items-center gap-2 text-sm font-semibold">
          <Icon aria-hidden className="size-4" />
          {title}
        </h2>
        {rows === null ? (
          <p className="text-sm text-muted-foreground">
            {t("cowork.agendaUnread")}
          </p>
        ) : (
          <ul className="flex flex-col gap-1">
            {rows.slice(0, 3).map((n) => (
              <li key={n.id}>
                <Link
                  href={coworkHref(org, n.id)}
                  className="flex items-baseline gap-3 text-sm underline-offset-4 hover:underline"
                >
                  <span className="w-28 shrink-0 text-muted-foreground">
                    {when(n)}
                  </span>
                  <span className="min-w-0 flex-1 truncate font-medium">
                    {n.name}
                  </span>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    {aside(n)}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </section>
    );
  const cards = [
    card(
      t("cowork.mySchedule"),
      Calendar,
      schedule,
      (n) =>
        n.schedule
          ? new Intl.DateTimeFormat(locale, {
              weekday: "short",
              hour: "2-digit",
              minute: "2-digit",
              hourCycle: "h23",
              timeZone,
            }).format(new Date(n.schedule.start))
          : "",
      (n) => n.parent.slice(n.parent.lastIndexOf("/") + 1),
    ),
    card(
      t("cowork.myTodos"),
      SquareCheck,
      todos,
      (n) => dueSaid(n.todo?.due, locale),
      (n) =>
        n.todo?.status === "waiting" || n.todo?.status === "doing"
          ? statusSaid(n.todo.status, t)
          : n.todo?.assignee
            ? name(n.todo.assignee)
            : "",
    ),
  ].filter((part) => part !== null);
  if (cards.length === 0) return null;
  return (
    <div
      className={cn(
        "grid grid-cols-1 gap-3",
        cards.length > 1 && "md:grid-cols-2",
      )}
    >
      {cards}
    </div>
  );
}

/**
 * A schedule's or a to-do's own fields on its page, with the bots'
 * runs on a to-do, the latest first.
 */
export function ItemSummary({
  node,
  people,
  rooms,
  t,
  locale,
  timeZone,
}: {
  node: CoworkNode;
  people: readonly CoworkPerson[];
  rooms: readonly CoworkNode[];
  t: Translate;
  locale: Locale;
  /** The reader's zone, which a schedule's time is shown in. */
  timeZone: string;
}) {
  const name = namer(people, t);
  const rows: [string, string][] = [];
  if (node.type === "schedule" && node.schedule) {
    const room = rooms.find((r) => r.id === node.schedule?.room);
    rows.push(
      [t("cowork.column.time"), scheduleSaid(node.schedule, locale, timeZone)],
      [
        t("cowork.column.attendees"),
        node.schedule.attendees.map(name).join(", ") || t("cowork.noAttendees"),
      ],
      [t("cowork.column.room"), room?.path ?? t("cowork.noRoom")],
    );
  } else if (node.type === "todo" && node.todo) {
    rows.push(
      [
        t("cowork.column.assignee"),
        node.todo.assignee ? name(node.todo.assignee) : t("cowork.nobody"),
      ],
      [
        t("cowork.accountable"),
        node.todo.accountable
          ? name(node.todo.accountable)
          : t("cowork.nobody"),
      ],
      [t("cowork.column.status"), statusSaid(node.todo.status, t)],
      [t("cowork.column.due"), dueSaid(node.todo.due, locale) || "—"],
    );
  } else {
    return null;
  }
  const runs = node.todo?.runs ?? [];
  return (
    <section
      aria-label={t(`cowork.type.${node.type}`)}
      className="flex flex-col gap-4"
    >
      <dl className="grid grid-cols-[10rem_1fr] gap-x-4 gap-y-1 text-sm">
        {rows.map(([term, value]) => (
          <div key={term} className="contents">
            <dt className="text-muted-foreground">{term}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      {node.type === "todo" && (
        <div className="flex flex-col gap-1 text-sm">
          <h2 className="font-semibold">{t("cowork.runs")}</h2>
          {runs.length === 0 ? (
            <p className="text-muted-foreground">{t("cowork.noRuns")}</p>
          ) : (
            <ol aria-label={t("cowork.runs")} className="flex flex-col gap-1">
              {[...runs].reverse().map((run) => (
                <li key={`${run.bot}-${run.at}`} className="flex gap-3">
                  <time
                    dateTime={run.at}
                    className="w-44 shrink-0 text-muted-foreground"
                  >
                    {new Intl.DateTimeFormat(locale, {
                      dateStyle: "medium",
                      timeStyle: "short",
                      hourCycle: "h23",
                    }).format(new Date(run.at))}
                  </time>
                  <span className="font-medium">{name(run.bot)}</span>
                  <span
                    className={
                      run.outcome === "failed" ? "text-destructive" : ""
                    }
                  >
                    {t(`cowork.run.${run.outcome}`)}
                  </span>
                  {run.note && (
                    <span className="min-w-0 flex-1">{run.note}</span>
                  )}
                </li>
              ))}
            </ol>
          )}
        </div>
      )}
    </section>
  );
}
