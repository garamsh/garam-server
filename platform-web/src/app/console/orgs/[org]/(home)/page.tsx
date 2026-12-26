import { CalendarDays, MessagesSquare, SquareCheck } from "lucide-react";
import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { z } from "zod";

import {
  agentDisplayName,
  getOrg,
  lookupAgents,
  lookupChatBots,
  lookupChats,
  lookupMyCoworkSchedule,
  lookupMyCoworkTodos,
  lookupOrgMembers,
  slugFromGrn,
} from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { coworkHref } from "../../../_components/cowork/links";
import { IntentLink } from "../../../_components/intent-link";
import { chatHref, orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";

type Params = { params: Promise<{ org: string }> };

/** Titles the route with the org's name; its identifier is not a title. */
export async function generateMetadata({ params }: Params): Promise<Metadata> {
  const org = await getOrg((await params).org);
  return { title: org.status === "ok" ? `${org.data.name} — garam` : "garam" };
}

/** One row of the day: what it is, the thing, and when. */
type Row = {
  kind: "todo" | "next" | "bots";
  href: string;
  text: string;
  when: string;
};

const ICON = {
  todo: SquareCheck,
  next: CalendarDays,
  bots: MessagesSquare,
} as const;

const TONE = {
  todo: "bg-ok/12 text-ok",
  next: "bg-primary/10 text-primary",
  bots: "bg-warn/12 text-warn",
} as const;

/**
 * Home: what is the caller's today in the organization (ADR-0358,
 * mockup S3-1). Under its name, how many bots and people it holds;
 * then one row each for the caller's next to-do, their next meeting and
 * the last thing one of the organization's bots said to them, each
 * opening the thing. A row with nothing in it is left out, and with
 * nothing in any the organization opens on Chat rather than on three
 * empty rows. A read garam did not answer is said, never taken for
 * nothing due. The organization is read for itself, so one the caller
 * cannot read answers 404 (ADR-0011).
 */
export default async function HomePage({ params }: Params) {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const { org: slug } = await params;
  const [org, people, agents, chatBots, todos, schedule, chats] =
    await Promise.all([
      getOrg(slug),
      lookupOrgMembers(slug),
      lookupAgents(slug),
      lookupChatBots(slug),
      lookupMyCoworkTodos(slug),
      lookupMyCoworkSchedule(slug, ...scheduleSpan()),
      lookupChats(slug),
    ]);

  if (org.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={slug} description={t("nav.home")} />
        <ApiUnreachable subject={t("home.subject")} />
      </div>
    );
  }

  const rows = todayRows({
    slug,
    todos,
    schedule,
    chats,
    agents,
    chatBots,
    locale,
    timeZone,
  });

  // A read the server refused holds nothing of the caller's; one it
  // never answered may, and is said rather than taken for nothing.
  const unread = [todos, schedule, chats].some(
    (read) => read.status === "unreachable",
  );
  if (rows.length === 0 && !unread) redirect(orgHref(slug, "chat"));

  // Bots are counted where their records were read, the cluster's
  // with them where those were.
  const botCount =
    agents.status === "ok"
      ? agents.data.length +
        (chatBots.status === "ok" ? chatBots.data.length : 0)
      : null;
  const counts = [
    ...(botCount !== null
      ? [
          t(botCount === 1 ? "home.count.bot.one" : "home.count.bot.other", {
            count: botCount,
          }),
        ]
      : []),
    ...(people.status === "ok"
      ? [
          t(
            people.data.length === 1
              ? "home.count.person.one"
              : "home.count.person.other",
            { count: people.data.length },
          ),
        ]
      : []),
  ];

  return (
    <div className="flex max-w-3xl flex-col gap-8">
      <PageHeader
        title={org.data.name}
        description={counts.length > 0 ? counts.join(" · ") : undefined}
      />
      {rows.length > 0 && (
        <ul aria-label={t("home.today")} className="flex flex-col gap-2">
          {rows.map((row) => (
            <TodayRow key={row.kind} row={row} t={t} />
          ))}
        </ul>
      )}
      {unread && <ApiUnreachable subject={t("home.today.subject")} />}
    </div>
  );
}

/** What the caller's reads hold for today, one row each, in order. */
function todayRows(
  {
    slug,
    todos,
    schedule,
    chats,
    agents,
    chatBots,
    locale,
    timeZone,
  }: {
    slug: string;
    todos: Awaited<ReturnType<typeof lookupMyCoworkTodos>>;
    schedule: Awaited<ReturnType<typeof lookupMyCoworkSchedule>>;
    chats: Awaited<ReturnType<typeof lookupChats>>;
    agents: Awaited<ReturnType<typeof lookupAgents>>;
    chatBots: Awaited<ReturnType<typeof lookupChatBots>>;
    locale: Locale;
    timeZone: string;
  },
  now = Date.now(),
): Row[] {
  const rows: Row[] = [];
  // The server lists the to-dos not done, the nearest due first, and
  // the schedules by start.
  const todo = todos.status === "ok" ? todos.data.entries[0]?.page : undefined;
  if (todo) {
    rows.push({
      kind: "todo",
      href: coworkHref(slug, todo.id),
      text: todo.title,
      when: dueSaid(todo.properties.due, locale),
    });
  }
  const next =
    schedule.status === "ok"
      ? schedule.data.entries
          .map(({ page }) => ({
            page,
            when: When.safeParse(page.properties.when),
          }))
          .flatMap(({ page, when }) =>
            when.success && Date.parse(when.data.end ?? when.data.start) >= now
              ? [{ page, start: when.data.start }]
              : [],
          )[0]
      : undefined;
  if (next) {
    rows.push({
      kind: "next",
      href: coworkHref(slug, next.page.id),
      text: next.page.title,
      when: startSaid(next.start, now, locale, timeZone),
    });
  }
  // The organization's bots, its records and those declared on its
  // clusters (ADR-0303), by GRN.
  const bots = new Map([
    ...(agents.status === "ok"
      ? agents.data.map(
          (agent) =>
            [
              agent.grn,
              agentDisplayName({
                name: agent.name ?? null,
                identifier: slugFromGrn(agent.grn),
              }),
            ] as const,
        )
      : []),
    ...(chatBots.status === "ok"
      ? chatBots.data.map((bot) => [bot.grn, bot.name] as const)
      : []),
  ]);
  const said =
    chats.status === "ok"
      ? chats.data.conversations
          .filter((c) => c.last && bots.has(c.last.sender))
          .sort(
            (a, b) =>
              Date.parse(b.last?.sentAt ?? "") -
              Date.parse(a.last?.sentAt ?? ""),
          )[0]
      : undefined;
  if (said?.last) {
    rows.push({
      kind: "bots",
      href: chatHref(slug, said.with),
      text: `${bots.get(said.last.sender)}: ${said.last.body}`,
      when: agoSaid(Date.parse(said.last.sentAt), now, locale),
    });
  }
  return rows;
}

function TodayRow({ row, t }: { row: Row; t: Translate }) {
  const Icon = ICON[row.kind];
  return (
    <li>
      <IntentLink
        href={row.href}
        className="flex items-center gap-4 rounded-xl border bg-card px-4 py-3 outline-none transition-colors hover:border-foreground/15 hover:bg-accent/40 focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <span
          aria-hidden
          className={`flex size-9 shrink-0 items-center justify-center rounded-lg ${TONE[row.kind]}`}
        >
          <Icon className="size-4.5" />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
            {t(`home.today.${row.kind}`)}
          </span>
          <span className="truncate">{row.text}</span>
        </span>
        {row.when && (
          <span className="shrink-0 text-xs text-muted-foreground">
            {row.when}
          </span>
        )}
      </IntentLink>
    </li>
  );
}

/** A page's `when`, as the server keeps a date. */
const When = z.object({ start: z.string(), end: z.string().optional() });

/** The span the next meeting is looked for in, within the 92 days asked at most. */
function scheduleSpan(): [Date, Date] {
  const now = Date.now();
  return [new Date(now), new Date(now + 90 * 24 * 60 * 60 * 1000)];
}

/** A due date, YYYY-MM-DD, as a day. */
function dueSaid(due: unknown, locale: Locale) {
  if (typeof due !== "string" || due === "") return "";
  return new Intl.DateTimeFormat(locale, {
    weekday: "short",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(new Date(`${due.slice(0, 10)}T00:00:00Z`));
}

/** When a meeting starts: its time today, else its day and time. */
function startSaid(
  from: string,
  now: number,
  locale: Locale,
  timeZone: string,
): string {
  const start = new Date(from);
  const day = (d: Date) =>
    new Intl.DateTimeFormat("en-CA", { timeZone }).format(d);
  const today = day(start) === day(new Date(now));
  return new Intl.DateTimeFormat(locale, {
    ...(today ? {} : { weekday: "short", month: "short", day: "numeric" }),
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  }).format(start);
}

/** How long ago a message came, in the largest whole unit. */
function agoSaid(at: number, now: number, locale: Locale): string {
  const minutes = Math.round((at - now) / 60000);
  const say = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
  if (Math.abs(minutes) < 60) return say.format(minutes, "minute");
  const hours = Math.round(minutes / 60);
  if (Math.abs(hours) < 24) return say.format(hours, "hour");
  return say.format(Math.round(hours / 24), "day");
}
