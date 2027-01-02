// What Home draws, shaped from the reads other screens already make.
// Each group is read on its own, so a slow or failed one holds no other
// back. A read the server refused holds nothing of the caller's; one it
// never answered is said (`failed`), never taken for nothing.
import { z } from "zod";

import {
  agentDisplayName,
  lookupAgents,
  lookupChatBots,
  lookupCoworkRecentPages,
  lookupMyCoworkSchedule,
  lookupMyCoworkTodos,
  lookupOrgMembers,
  slugFromGrn,
} from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import { translator, type Translate } from "@/lib/messages";

import { coworkHref } from "../../../../_components/cowork/links";

/** Who a row is about, as it is drawn. */
export type Face =
  | { kind: "person"; name: string }
  | { kind: "todo" | "meeting" | "page" | "file" };

export type Row = {
  key: string;
  face: Face;
  href: string;
  title: string;
  sub?: string;
  time?: string;
};

export type Group = {
  rows: Row[];
  /** How many there are, where more than the rows drawn. */
  count: number;
  /** A read garam never answered, which may hold something. */
  failed: boolean;
};

/** How many rows "Your turn" draws, and how many the documents. */
const TURNS = 5;
const LATEST = 3;
/** The rows meetings hold against everything else that waits. */
const MEETINGS_KEPT = 2;

type Ctx = {
  org: string;
  locale: Locale;
  timeZone: string;
  t: Translate;
  now: number;
  people: ReturnType<typeof lookupOrgMembers>;
  bots: Promise<Map<string, string>>;
};

export type HomeReads = ReturnType<typeof readHome>;

/** Starts every read of Home at once; each group resolves on its own. */
export function readHome(org: string, locale: Locale, timeZone: string) {
  const agents = lookupAgents(org);
  const chatBots = lookupChatBots(org);
  const people = lookupOrgMembers(org);
  // The names of the organization's bots, its records and those
  // declared on its clusters (ADR-0303), by GRN.
  const bots = Promise.all([agents, chatBots]).then(
    ([records, declared]) =>
      new Map<string, string>([
        ...(records.status === "ok"
          ? records.data.map((agent): [string, string] => [
              agent.grn,
              agentDisplayName({
                name: agent.name ?? null,
                identifier: slugFromGrn(agent.grn),
              }),
            ])
          : []),
        ...(declared.status === "ok"
          ? declared.data.map((bot): [string, string] => [bot.grn, bot.name])
          : []),
      ]),
  );
  const ctx: Ctx = {
    org,
    locale,
    timeZone,
    t: translator(locale),
    now: Date.now(),
    people,
    bots,
  };
  return {
    agents,
    chatBots,
    people,
    turn: readTurn(ctx),
    documents: readDocuments(ctx),
  };
}

/** A page's `when`, as the server keeps a date. */
const When = z.object({ start: z.string(), end: z.string().optional() });

/** The span today's meetings are looked for in. */
function scheduleSpan(now: number): [Date, Date] {
  return [new Date(now), new Date(now + 2 * 24 * 60 * 60 * 1000)];
}

/**
 * What waits for the caller: their to-dos due by today and the next
 * one, and the meetings of today that have not ended.
 */
async function readTurn(ctx: Ctx): Promise<Group> {
  const { org, now, t } = ctx;
  const [todos, schedule] = await Promise.all([
    lookupMyCoworkTodos(org),
    lookupMyCoworkSchedule(org, ...scheduleSpan(now)),
  ]);

  const failed =
    todos.status === "unreachable" || schedule.status === "unreachable";

  const today = dayOf(now, ctx.timeZone);
  const open =
    todos.status === "ok" ? todos.data.entries.map((entry) => entry.page) : [];
  const due = (value: unknown) =>
    typeof value === "string" ? value.slice(0, 10) : "";
  const pressing = open.filter((page) => {
    const day = due(page.properties.due);
    return day !== "" && day <= today;
  });
  const next = open.find((page) => !pressing.includes(page));
  const listed = next ? [...pressing, next] : pressing;

  const meetings = (
    schedule.status === "ok" ? schedule.data.entries : []
  ).flatMap(({ page }) => {
    const when = When.safeParse(page.properties.when);
    if (!when.success) return [];
    const { start, end } = when.data;
    const allDay = start.length === 10;
    const startsToday = allDay
      ? start <= today
      : dayOf(start, ctx.timeZone) <= today;
    const over = allDay
      ? due(end ?? start) < today
      : Date.parse(end ?? start) < now;
    return startsToday && !over ? [{ page, start, allDay }] : [];
  });
  meetings.sort((a, b) => Date.parse(a.start) - Date.parse(b.start));

  const count = listed.length + meetings.length;
  // A full day of meetings must not hide what waits to be done: past
  // the two earliest they take only the rows nothing else needs.
  const shownMeetings = meetings.slice(
    0,
    Math.min(TURNS, Math.max(MEETINGS_KEPT, TURNS - listed.length)),
  );
  const shownTodos = listed.slice(0, TURNS - shownMeetings.length);

  const [bots, people] = await Promise.all([ctx.bots, ctx.people]);
  const todoRows = shownTodos.map((page): Row => {
    const when = due(page.properties.due);
    return {
      key: `todo-${page.id}`,
      href: coworkHref(org, page.id),
      face: { kind: "todo" },
      title: page.title,
      sub: when ? dueSaid(when, today, ctx) : undefined,
    };
  });

  const names = new Map(
    people.status === "ok"
      ? people.data.map((one) => [one.userGrn, one.nickname])
      : [],
  );
  const meetingRows = shownMeetings.map(({ page, start, allDay }): Row => {
    const attendees = Array.isArray(page.properties.attendees)
      ? page.properties.attendees
      : [];
    // Only those the organization's reads name.
    const named = attendees.flatMap((one) => {
      if (typeof one !== "string") return [];
      const name = names.get(one) ?? bots.get(one);
      return name ? [name] : [];
    });
    const at = allDay
      ? t("home.turn.allDay")
      : t("home.turn.todayAt", { time: clock(start, ctx) });
    const minutes = Math.ceil((Date.parse(start) - now) / 60000);
    const who =
      named.length === 2
        ? t("home.turn.two", { a: named[0], b: named[1] })
        : named.join(", ");
    return {
      key: `meeting-${page.id}`,
      href: coworkHref(org, page.id),
      face: { kind: "meeting" },
      title: page.title,
      sub: who ? `${at}, ${who}` : at,
      time:
        !allDay && minutes > 0 && minutes <= 60
          ? agoSaid(Date.parse(start), now, ctx.locale)
          : undefined,
    };
  });

  return {
    rows: [...todoRows, ...meetingRows],
    count,
    failed,
  };
}

/** The pages and files that changed last. */
async function readDocuments(ctx: Ctx): Promise<Group> {
  const [recent, people, bots] = await Promise.all([
    lookupCoworkRecentPages(ctx.org),
    ctx.people,
    ctx.bots,
  ]);
  const names = new Map(
    people.status === "ok"
      ? people.data.map((one) => [one.userGrn, one.nickname])
      : [],
  );
  const pages =
    recent.status === "ok"
      ? recent.data.pages.filter(
          (page) => page.kind !== "chat_room" && !page.trashedAt,
        )
      : [];
  const rows = pages.slice(0, LATEST).map((page): Row => {
    const name = names.get(page.editor) ?? bots.get(page.editor);
    const uploaded = page.kind === "file" && page.changedAt === page.createdAt;
    return {
      key: `page-${page.id}`,
      href: coworkHref(ctx.org, page.id),
      face: { kind: page.kind === "file" ? "file" : "page" },
      title: page.title || ctx.t("home.documents.untitled"),
      // Someone this caller's reads do not name is left unnamed.
      sub: name
        ? ctx.t(
            uploaded ? "home.documents.uploadedBy" : "home.documents.editedBy",
            { name },
          )
        : undefined,
      time: agoSaid(Date.parse(page.changedAt), ctx.now, ctx.locale),
    };
  });
  return { rows, count: rows.length, failed: recent.status === "unreachable" };
}

/** The day of a moment where the reader is, as YYYY-MM-DD. */
function dayOf(at: number | string, timeZone: string): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone }).format(new Date(at));
}

function clock(at: string, { locale, timeZone }: Ctx): string {
  return new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  }).format(new Date(at));
}

/** A due date, YYYY-MM-DD, against today. */
function dueSaid(due: string, today: string, { t, locale }: Ctx): string {
  if (due === today) return t("home.turn.dueToday");
  const day = new Intl.DateTimeFormat(locale, {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(new Date(`${due}T00:00:00Z`));
  return t("home.turn.dueOn", { day });
}

/** How far a moment is from now, in the largest whole unit. */
function agoSaid(at: number, now: number, locale: Locale): string {
  const minutes = Math.round((at - now) / 60000);
  const say = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  if (Math.abs(minutes) < 60) return say.format(minutes, "minute");
  const hours = Math.round(minutes / 60);
  if (Math.abs(hours) < 24) return say.format(hours, "hour");
  return say.format(Math.round(hours / 24), "day");
}
