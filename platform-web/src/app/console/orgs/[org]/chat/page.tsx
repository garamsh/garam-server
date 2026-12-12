import { MessagesSquare } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { LocalTime } from "@/components/local-time";
import { MemberMark } from "@/components/member-mark";
import { getSession } from "@/features/auth";
import {
  agentDisplayName,
  lookupAgents,
  lookupChatMessages,
  lookupChats,
  lookupGroups,
  lookupOrgMembers,
  lookupRegisteredBots,
  slugFromGrn,
  type ChatMessages,
  type Conversation,
} from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { cn } from "@garam/design/lib/utils";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { EmptyState } from "../../../_components/empty-state";
import { orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";
import { Composer } from "./_components/composer";
import { MarkRead } from "./_components/mark-read";

/** Head metadata for the chat route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("chat.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ with?: string; before?: string; chats?: string }>;
};

const ROW =
  "flex h-9 items-center gap-3 rounded-lg px-3 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-accent-foreground";

/**
 * The organization's chat (ADR-0274, mockup 8 OChat): the caller's
 * groups and direct chats with an unread count on each, and the one
 * open beside them with its messages and where to write. A person and a
 * bot are one kind of participant here: both are named and drawn alike,
 * since only the administration screens say which is which (ADR-0265).
 * Opening a conversation marks it read. A read the server refused or
 * never answered is said, never shown as an empty chat.
 */
export default async function ChatPage({ params, searchParams }: Params) {
  const t = translator(await readLocale());
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const open = query.with;
  const locale = await readLocale();

  const [chats, members, agents, bots, groups, session, thread] =
    await Promise.all([
      lookupChats(org, query.chats),
      lookupOrgMembers(org),
      lookupAgents(org),
      lookupRegisteredBots(org),
      lookupGroups(org),
      getSession(),
      open
        ? lookupChatMessages(org, open, query.before)
        : Promise.resolve(undefined),
    ]);
  const permissions = await checkPermissions(org, {
    post: { action: "iam:chat.post" },
  });

  if (chats.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("chat.title")} />
        <ApiUnreachable subject={t("chat.subject")} />
      </div>
    );
  }
  if (chats.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("chat.title")} />
        <RefusedRead subject={t("chat.subject")} />
      </div>
    );
  }

  // Who each GRN is: a name where one was read, else the GRN's own
  // identifier, so a participant whose list was refused is still shown.
  const names = new Map<string, string>();
  if (members.status === "ok") {
    for (const member of members.data) {
      names.set(member.userGrn, member.nickname ?? slugFromGrn(member.userGrn));
    }
  }
  if (agents.status === "ok") {
    for (const agent of agents.data) {
      names.set(
        agent.grn,
        agentDisplayName({
          identifier: slugFromGrn(agent.grn),
          name: agent.name ?? null,
        }),
      );
    }
  }
  if (bots.status === "ok") {
    for (const bot of bots.data) names.set(bot.grn, bot.name);
  }
  if (groups.status === "ok") {
    for (const group of groups.data) names.set(group.grn, group.name);
  }
  const nameOf = (grn: string) => names.get(grn) ?? slugFromGrn(grn);
  const me = session.status === "signed-in" ? session.user.grn : null;

  const conversations = chats.data.conversations;
  const groupChats = conversations.filter((c) => c.group);
  const directChats = conversations.filter((c) => !c.group);
  // The open conversation may be on another page of the list, so what
  // is known of it is read where it is found; a group is named by its
  // GRN, and an unread count that is not known is asked to be marked.
  const current = conversations.find((c) => c.with === open);

  // Who a new chat can start with: the other members, the agents and the
  // active registered bots, which are the ones a message is accepted
  // for, without a chat with them yet.
  const startable = new Map<string, string>();
  if (members.status === "ok") {
    for (const member of members.data) {
      startable.set(member.userGrn, nameOf(member.userGrn));
    }
  }
  if (agents.status === "ok") {
    for (const agent of agents.data)
      startable.set(agent.grn, nameOf(agent.grn));
  }
  if (bots.status === "ok") {
    for (const bot of bots.data) {
      if (bot.state === "active") startable.set(bot.grn, bot.name);
    }
  }
  const started = new Set(conversations.map((c) => c.with));
  const candidates = [...startable.entries()]
    .filter(([grn]) => grn !== me && !started.has(grn))
    .sort((a, b) => a[1].localeCompare(b[1]));

  const href = (grn: string) =>
    `${orgHref(org, "chat")}?with=${encodeURIComponent(grn)}`;
  const listHref = (cursor?: string) => {
    const query = new URLSearchParams({
      ...(open ? { with: open } : {}),
      ...(cursor ? { chats: cursor } : {}),
    }).toString();
    return query ? `${orgHref(org, "chat")}?${query}` : orgHref(org, "chat");
  };

  const row = (c: Conversation) => (
    <li key={c.with}>
      <Link
        href={href(c.with)}
        aria-current={c.with === open ? "page" : undefined}
        className={ROW}
      >
        {c.group ? (
          <span
            aria-hidden="true"
            className="w-8 text-center text-lg font-medium text-muted-foreground"
          >
            #
          </span>
        ) : (
          <MemberMark kind="person" name={nameOf(c.with)} />
        )}
        <span className="flex-1 truncate">{nameOf(c.with)}</span>
        {c.unread > 0 && (
          <span
            aria-label={t("chat.unread", { count: c.unread })}
            className="inline-flex min-w-5 items-center justify-center rounded-full bg-primary px-1.5 text-xs font-medium text-primary-foreground tabular-nums"
          >
            {c.unread}
          </span>
        )}
      </Link>
    </li>
  );

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("chat.title")}
        count={chats.data.unread > 0 ? chats.data.unread : undefined}
      />
      <div className="grid gap-6 md:grid-cols-[16rem_1fr]">
        <nav aria-label={t("chat.list")} className="flex flex-col gap-4">
          {groupChats.length > 0 && (
            <section className="flex flex-col gap-1">
              <h2 className="px-3 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                {t("chat.groups")}
              </h2>
              <ul className="flex flex-col gap-1">{groupChats.map(row)}</ul>
            </section>
          )}
          {directChats.length > 0 && (
            <section className="flex flex-col gap-1">
              <h2 className="px-3 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                {t("chat.direct")}
              </h2>
              <ul className="flex flex-col gap-1">{directChats.map(row)}</ul>
            </section>
          )}
          {conversations.length === 0 && (
            <p className="px-3 text-sm text-muted-foreground">
              {t("chat.empty")}
            </p>
          )}
          {(chats.data.next || query.chats) && (
            <p className="flex flex-col gap-1 px-3 text-sm">
              {chats.data.next && (
                <Link href={listHref(chats.data.next)} className="underline">
                  {t("chat.moreChats")}
                </Link>
              )}
              {query.chats && (
                <Link href={listHref()} className="underline">
                  {t("chat.latestChats")}
                </Link>
              )}
            </p>
          )}
          <details className="group rounded-lg border">
            <summary className="flex h-9 cursor-pointer items-center px-3 text-sm font-medium">
              {t("chat.new")}
            </summary>
            {candidates.length === 0 ? (
              <p className="px-3 pb-3 text-sm text-muted-foreground">
                {t("chat.nobody")}
              </p>
            ) : (
              <ul
                aria-label={t("chat.newTo")}
                className="flex flex-col gap-1 p-2"
              >
                {candidates.map(([grn, name]) => (
                  <li key={grn}>
                    <Link href={href(grn)} className={ROW}>
                      <MemberMark kind="person" name={name} />
                      <span className="flex-1 truncate">{name}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </details>
        </nav>

        <section
          aria-label={t("chat.messages")}
          className={cn("flex min-w-0 flex-col gap-4")}
        >
          {open === undefined || thread === undefined ? (
            <EmptyState icon={MessagesSquare} title={t("chat.choose")} />
          ) : thread.status === "unreachable" ? (
            <ApiUnreachable subject={t("chat.subject")} />
          ) : thread.status === "forbidden" ? (
            <RefusedRead subject={t("chat.subject")} />
          ) : (
            <Thread
              org={org}
              withGrn={open}
              group={isGroupGrn(open)}
              unread={current?.unread ?? 1}
              page={thread.data}
              before={query.before}
              mayPost={permissions.get("post") !== "denied"}
              nameOf={nameOf}
              me={me}
              locale={locale}
              t={t}
            />
          )}
        </section>
      </div>
    </div>
  );
}

/** Whether a GRN names a group of an organization: `grn:acme/iam/group/eng`. */
function isGroupGrn(value: string): boolean {
  const [, service, type] = value.split("/");
  return service === "iam" && type === "group";
}

function Thread({
  org,
  withGrn,
  group,
  unread,
  page,
  before,
  mayPost,
  nameOf,
  me,
  locale,
  t,
}: {
  org: string;
  withGrn: string;
  group: boolean;
  unread: number;
  page: ChatMessages;
  /** The cursor this page was read with, for a way back to the latest. */
  before: string | undefined;
  /** Whether the caller's own `iam:chat.post` is not denied. */
  mayPost: boolean;
  nameOf: (grn: string) => string;
  me: string | null;
  locale: Awaited<ReturnType<typeof readLocale>>;
  t: ReturnType<typeof translator>;
}) {
  const name = nameOf(withGrn);
  const messages = page.messages;
  const thread = (cursor?: string) =>
    `${orgHref(org, "chat")}?${new URLSearchParams({
      with: withGrn,
      ...(cursor ? { before: cursor } : {}),
    })}`;
  return (
    <>
      <header className="flex items-center gap-3 border-b pb-3">
        <MemberMark kind={group ? "team" : "person"} name={name} />
        <div className="flex min-w-0 flex-col">
          <h2 className="truncate text-lg font-semibold">
            {group ? `#${name}` : name}
          </h2>
          {group && (
            <p className="text-sm text-muted-foreground">{t("chat.group")}</p>
          )}
        </div>
      </header>
      {page.next && (
        <Link href={thread(page.next)} className="text-sm underline">
          {t("chat.older")}
        </Link>
      )}
      {messages.length === 0 ? (
        <p className="py-6 text-sm text-muted-foreground">
          {t("chat.noMessages")}
        </p>
      ) : (
        <ol className="flex flex-col gap-4">
          {messages.map((message) => (
            <li key={message.id} className="flex gap-3">
              <MemberMark kind="person" name={nameOf(message.sender)} />
              <div className="flex min-w-0 flex-col gap-0.5">
                <p className="flex items-baseline gap-2">
                  <span className="font-semibold">
                    {message.sender === me
                      ? t("chat.you")
                      : nameOf(message.sender)}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    <LocalTime value={message.sentAt} locale={locale} />
                  </span>
                </p>
                <p className="wrap-anywhere whitespace-pre-wrap">
                  {message.body}
                </p>
              </div>
            </li>
          ))}
        </ol>
      )}
      {before && (
        <Link href={thread()} className="text-sm underline">
          {t("chat.latest")}
        </Link>
      )}
      <MarkRead
        org={org}
        withGrn={withGrn}
        unread={unread}
        latest={messages.at(-1)?.id ?? ""}
      />
      {!page.canPost ? (
        <p className="text-sm text-muted-foreground">
          {t("chat.closed", { name })}
        </p>
      ) : (
        mayPost && (
          <Composer
            org={org}
            to={withGrn}
            placeholder={
              group
                ? t("chat.messageToGroup", { name })
                : t("chat.messageTo", { name })
            }
          />
        )
      )}
    </>
  );
}
