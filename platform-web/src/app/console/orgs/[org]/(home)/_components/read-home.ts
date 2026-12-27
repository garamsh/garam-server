// What Home draws, shaped from the reads other screens already make.
// Each group is read on its own, so a slow or failed one holds no other
// back. A read the server refused holds nothing of the caller's; one it
// never answered is said (`failed`), never taken for nothing.
import { z } from "zod";

import {
  agentDisplayName,
  lookupAgents,
  lookupChatBots,
  lookupChats,
  lookupCoworkRecentPages,
  lookupMyChatCards,
  lookupMyCoworkSchedule,
  lookupMyCoworkTodos,
  lookupMyTasks,
  lookupOrgMembers,
  lookupQuestions,
  slugFromGrn,
} from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import { translator, type Translate } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import { coworkHref } from "../../../../_components/cowork/links";
import { chatHref } from "../../../../_components/navigation";

/** Who a row is about, as it is drawn. */
export type Face =
  | { kind: "bot"; id: string; look?: components["schemas"]["BotLook"] }
  | { kind: "person"; name: string }
  | { kind: "todo" | "meeting" | "page" | "file" };

export type Row = {
  key: string;
  face: Face;
  href: string;
  title: string;
  sub?: string;
  time?: string;
  /** The word of the row's button; the row itself is the link without one. */
  action?: string;
};

export type Group = {
  rows: Row[];
  /** How many there are, where more than the rows drawn. */
  count: number;
  /** A read garam never answered, which may hold something. */
  failed: boolean;
};

/** How many rows "Your turn" draws, and how many the other groups. */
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
  bots: Promise<Map<string, BotKnown>>;
};

type BotKnown = { name: string; look?: components["schemas"]["BotLook"] };

export type HomeReads = ReturnType<typeof readHome>;

/** Starts every read of Home at once; each group resolves on its own. */
export function readHome(org: string, locale: Locale, timeZone: string) {
  const agents = lookupAgents(org);
  const chatBots = lookupChatBots(org);
  const people = lookupOrgMembers(org);
  // The organization's bots, its records and those declared on its
  // clusters (ADR-0303), by GRN.
  const bots = Promise.all([agents, chatBots]).then(
    ([records, declared]) =>
      new Map<string, BotKnown>([
        ...(records.status === "ok"
          ? records.data.map((agent): [string, BotKnown] => [
              agent.grn,
              {
                name: agentDisplayName({
                  name: agent.name ?? null,
                  identifier: slugFromGrn(agent.grn),
                }),
              },
            ])
          : []),
        ...(declared.status === "ok"
          ? declared.data.map((bot): [string, BotKnown] => [
              bot.grn,
              { name: bot.name, look: bot.look },
            ])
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
    said: readSaid(ctx),
    documents: readDocuments(ctx),
  };
}

/**
 * Whether Home has nothing to draw. It answers as soon as one group
 * holds a row or went unanswered, and otherwise once every group has
 * answered, so a slow group holds the screen back only while no other
 * has anything on it.
 */
export function holdsNothing(reads: HomeReads): Promise<boolean> {
  return new Promise((resolve, reject) => {
    const looked = [reads.turn, reads.said, reads.documents].map(
      async (group) => {
        const { rows, failed } = await group;
        if (rows.length > 0 || failed) resolve(false);
      },
    );
    Promise.all(looked).then(() => resolve(true), reject);
  });
}

/** A page's `when`, as the server keeps a date. */
const When = z.object({ start: z.string(), end: z.string().optional() });

/** The span today's meetings are looked for in. */
function scheduleSpan(now: number): [Date, Date] {
  return [new Date(now), new Date(now + 2 * 24 * 60 * 60 * 1000)];
}

/**
 * What waits for the caller: the tasks and questions the Inbox counts
 * in this organization, their to-dos due by today and the next one, and
 * the meetings of today that have not ended.
 */
async function readTurn(ctx: Ctx): Promise<Group> {
  const { org, now, t } = ctx;
  const [tasks, cards, todos, schedule] = await Promise.all([
    lookupMyTasks(undefined, org),
    lookupMyChatCards(undefined, org),
    lookupMyCoworkTodos(org),
    lookupMyCoworkSchedule(org, ...scheduleSpan(now)),
  ]);

  // A server that holds no tasks or cards answers 404, and 403 refuses.
  const unread = (read: typeof tasks | typeof cards) =>
    read.ok
      ? (read.value.orgs?.some(
          (one) => one.org === org && one.state !== "read",
        ) ?? false)
      : read.status !== 404 && read.status !== 403;
  const failed =
    unread(tasks) ||
    unread(cards) ||
    todos.status === "unreachable" ||
    schedule.status === "unreachable";

  const mine = tasks.ok
    ? tasks.value.tasks.filter((task) => task.org === org)
    : [];
  // As garam's `counts.yours` does: their turn, not put off, and not one
  // they gave themselves, have not begun and are asked nothing in.
  const counted = mine.filter(
    (task) =>
      task.stage === "yours" &&
      !task.later &&
      (task.questions > 0 ||
        task.status !== "planned" ||
        task.requestedBy.id !== task.assignee.id),
  );
  const waiting = cards.ok
    ? cards.value.cards.filter((card) => card.org === org && !card.task)
    : [];

  const today = dayOf(now, ctx.timeZone);
  // A task that is not the caller's turn, or is put off, is no to-do of
  // theirs today; one already in a row is not said twice.
  const settled = new Set(
    mine
      .filter((task) => task.stage !== "yours" || task.later)
      .map((task) => task.page),
  );
  for (const task of counted) settled.add(task.page);
  const open = (
    todos.status === "ok" ? todos.data.entries.map((entry) => entry.page) : []
  ).filter((page) => !settled.has(page.id));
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

  const count =
    counted.length + waiting.length + listed.length + meetings.length;
  // A full day of meetings must not hide what waits for an answer:
  // past the two earliest they take only the rows nothing else needs.
  const others = counted.length + waiting.length + listed.length;
  const shownMeetings = meetings.slice(
    0,
    Math.min(TURNS, Math.max(MEETINGS_KEPT, TURNS - others)),
  );
  let room = TURNS - shownMeetings.length;
  const take = <T>(list: T[]) => {
    const taken = list.slice(0, room);
    room -= taken.length;
    return taken;
  };
  // What a bot or a person asked and waits to hear comes first, and keeps
  // its row however much else waits.
  const shownAsked = take(counted.filter((task) => task.questions > 0));
  const shownCards = take(waiting);
  const shownGiven = take(counted.filter((task) => task.questions === 0));
  const shownTodos = take(listed);

  const [bots, people] = await Promise.all([ctx.bots, ctx.people]);
  const inbox = (open: string) =>
    `/console/inbox?in=${encodeURIComponent(org)}&open=${encodeURIComponent(open)}`;

  const taskRows = await Promise.all(
    [...shownAsked, ...shownGiven].map(async (task): Promise<Row> => {
      const key = `task-${task.page}`;
      const href = inbox(`${task.org}/${task.page}`);
      if (task.questions > 0) {
        const read = await lookupQuestions(task.org, task.page);
        const asked = read.ok
          ? read.value.questions.find((q) => !q.answer && !q.withdrawnAt)
          : undefined;
        const by = asked?.by ?? task.last.by;
        return {
          key,
          href,
          face: faceOf(by),
          title: asked?.text ?? task.title,
          sub: asked ? `${by.name}, ${task.title}` : by.name,
          action: t("home.answer"),
        };
      }
      const given = task.requestedBy.id !== task.assignee.id;
      const when = due(task.due?.start);
      return {
        key,
        href,
        face: given ? faceOf(task.requestedBy) : { kind: "todo" },
        title: task.title,
        sub: [
          given
            ? t("home.turn.givenBy", { name: task.requestedBy.name })
            : null,
          when ? dueSaid(when, today, ctx) : null,
        ]
          .filter(Boolean)
          .join(", "),
        time: momentSaid(task.last.at, ctx),
      };
    }),
  );
  const cardRows = shownCards.map((card): Row => {
    const bot = bots.get(card.bot);
    return {
      key: `card-${card.id}`,
      href: chatHref(org, card.bot),
      face: { kind: "bot", id: card.bot, look: bot?.look },
      title: card.message,
      sub: card.botName ?? bot?.name,
      action: t("home.answer"),
    };
  });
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
      const name = names.get(one) ?? bots.get(one)?.name;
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
    rows: [
      ...taskRows.slice(0, shownAsked.length),
      ...cardRows,
      ...taskRows.slice(shownAsked.length),
      ...todoRows,
      ...meetingRows,
    ],
    count,
    failed,
  };
}

/** What the organization's bots last said to the caller. */
async function readSaid(ctx: Ctx): Promise<Group> {
  const [chats, bots] = await Promise.all([lookupChats(ctx.org), ctx.bots]);
  const said =
    chats.status === "ok"
      ? chats.data.conversations
          .flatMap((c) =>
            c.last && bots.has(c.last.sender) && c.last.body.trim() !== ""
              ? [{ with: c.with, last: c.last }]
              : [],
          )
          .sort((a, b) => Date.parse(b.last.sentAt) - Date.parse(a.last.sentAt))
      : [];
  const rows = said.slice(0, LATEST).map(({ with: grn, last }): Row => {
    const bot = bots.get(last.sender);
    return {
      key: `said-${grn}`,
      href: chatHref(ctx.org, grn),
      face: { kind: "bot", id: last.sender, look: bot?.look },
      title: bot?.name ?? "",
      // The bot's own words, cut by the row's width and never rewritten.
      sub: last.body,
      time: momentSaid(last.sentAt, ctx),
    };
  });
  return { rows, count: rows.length, failed: chats.status === "unreachable" };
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
    const name = names.get(page.editor) ?? bots.get(page.editor)?.name;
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

function faceOf(who: {
  id: string;
  name: string;
  bot: boolean;
  look?: components["schemas"]["BotLook"];
}): Face {
  return who.bot
    ? { kind: "bot", id: who.id, look: who.look }
    : { kind: "person", name: who.name };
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

/** When a message came: its time today, yesterday, else its day. */
function momentSaid(at: string, ctx: Ctx): string {
  const { now, locale, timeZone } = ctx;
  const day = dayOf(at, timeZone);
  if (day === dayOf(now, timeZone)) return clock(at, ctx);
  if (day === dayOf(now - 24 * 60 * 60 * 1000, timeZone)) {
    return new Intl.RelativeTimeFormat(locale, { numeric: "auto" }).format(
      -1,
      "day",
    );
  }
  return new Intl.DateTimeFormat(locale, {
    month: "short",
    day: "numeric",
    timeZone,
  }).format(new Date(at));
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
