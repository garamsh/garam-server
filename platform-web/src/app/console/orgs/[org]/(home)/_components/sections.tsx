import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer } from "@garam/design/lib/bot-look";
import {
  CalendarDays,
  ChevronRight,
  FileText,
  Paperclip,
  SquareCheck,
} from "lucide-react";
import { redirect } from "next/navigation";

import type { Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { IntentLink } from "../../../../_components/intent-link";
import { orgHref } from "../../../../_components/navigation";
import type { Face, Group, HomeReads, Row } from "./read-home";

/** How many bots and people the organization holds, beside its name. */
export async function Counts({ reads, t }: { reads: HomeReads; t: Translate }) {
  const [agents, chatBots, people] = await Promise.all([
    reads.agents,
    reads.chatBots,
    reads.people,
  ]);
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
  if (counts.length === 0) return null;
  return <p className="text-sm text-muted-foreground">{counts.join(", ")}</p>;
}

/** One group of Home. A group with nothing in it is not drawn. */
export async function Section({
  group,
  title,
  link,
  unread,
  counted,
  half,
}: {
  group: Promise<Group>;
  title: string;
  link: { href: string; label: string };
  /** What an unanswered read is called. */
  unread: string;
  /** Whether the title says how many there are. */
  counted?: boolean;
  /** Whether it shares its line with another past a phone's width. */
  half?: boolean;
}) {
  const { rows, count, failed } = await group;
  if (rows.length === 0 && !failed) return null;
  return (
    <section
      aria-label={title}
      className={`min-w-0 ${half ? "" : "sm:col-span-2 sm:pt-2"}`}
    >
      <div className="mb-2.5 flex min-h-8 items-center justify-between gap-3 text-[15px] font-semibold sm:mb-3">
        <h2>
          {title}
          {counted && count > 0 && (
            <span className="ml-2 text-sm font-normal text-muted-foreground tabular-nums">
              {count}
            </span>
          )}
        </h2>
        <IntentLink
          href={link.href}
          className="flex items-center gap-1 rounded-sm text-[13.5px] font-normal text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          {link.label}
          <ChevronRight aria-hidden className="size-3.5" />
        </IntentLink>
      </div>
      {rows.length > 0 && (
        <ul
          aria-label={title}
          className="overflow-hidden rounded-xl border bg-card"
        >
          {rows.map((row) => (
            <HomeRow key={row.key} row={row} compact={half} />
          ))}
        </ul>
      )}
      {failed && (
        <div className={rows.length > 0 ? "mt-3" : undefined}>
          <ApiUnreachable subject={unread} />
        </div>
      )}
    </section>
  );
}

function HomeRow({ row, compact }: { row: Row; compact?: boolean }) {
  return (
    <li className="relative not-first:before:absolute not-first:before:inset-x-4.5 not-first:before:top-0 not-first:before:border-t not-first:before:border-border">
      <IntentLink
        href={row.href}
        className={`flex min-h-15 items-center gap-3.5 px-3.5 py-3 outline-none transition-colors hover:bg-accent/40 focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset sm:px-4.5 sm:py-2.5 ${compact ? "" : "sm:min-h-16"}`}
      >
        <RowFace face={row.face} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-sm font-semibold">{row.title}</span>
          {row.sub && (
            <span className="mt-0.5 truncate text-[13px] text-muted-foreground">
              {row.sub}
            </span>
          )}
        </span>
        {row.time && (
          <span className="shrink-0 text-[13px] whitespace-nowrap text-muted-foreground">
            {row.time}
          </span>
        )}
        {row.action && (
          <span className="flex h-9 shrink-0 items-center rounded-lg border border-foreground/16 px-3 text-sm font-[550] sm:h-auto sm:px-3.75 sm:py-2">
            {row.action}
          </span>
        )}
      </IntentLink>
    </li>
  );
}

const TILE = {
  todo: SquareCheck,
  meeting: CalendarDays,
  page: FileText,
  file: Paperclip,
} as const;

function RowFace({ face }: { face: Face }) {
  if (face.kind === "bot") {
    return (
      <span aria-hidden className="flex size-8 shrink-0 rounded-full sm:mx-0.5">
        <BotAvatar
          botId={face.id}
          look={face.look && lookOfAnswer(face.look, face.id)}
          size={32}
          headOnly
        />
      </span>
    );
  }
  if (face.kind === "person") {
    return (
      <span
        aria-hidden
        className="flex size-8 shrink-0 items-center justify-center rounded-full bg-muted text-[13px] text-muted-foreground sm:mx-0.5"
      >
        {[...face.name][0]}
      </span>
    );
  }
  const Icon = TILE[face.kind];
  return (
    <span
      aria-hidden
      className="flex size-9 shrink-0 items-center justify-center rounded-[9px] border text-muted-foreground"
    >
      <Icon className="size-4.5" />
    </span>
  );
}

/**
 * An organization with nothing in any group opens on Chat rather than
 * on an empty page. An unanswered read may hold something, so it stays.
 */
export async function ChatWhenNothing({
  org,
  reads,
}: {
  org: string;
  reads: HomeReads;
}) {
  const groups = await Promise.all([reads.turn, reads.said, reads.documents]);
  if (groups.every((group) => group.rows.length === 0 && !group.failed)) {
    redirect(orgHref(org, "chat"));
  }
  return null;
}
