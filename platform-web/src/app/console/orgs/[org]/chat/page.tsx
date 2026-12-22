import { MessagesSquare } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { LocalTime } from "@/components/local-time";
import { MemberMark } from "@/components/member-mark";
import { Markdown } from "@/components/markdown";
import { Button } from "@garam/design/ui/button";
import { getSession } from "@/features/auth";
import { tasksServed } from "@/features/orgs/actions";
import {
  lookupAgents,
  lookupChatBots,
  lookupChatMessages,
  lookupChats,
  lookupCoworkPeople,
  type CoworkPerson,
  lookupGroups,
  lookupOrgMembers,
  lookupRegisteredBots,
  type ChatMessages,
} from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { cn } from "@garam/design/lib/utils";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { chatNames } from "../../../_components/chat-names";
import { ChatRow } from "../../../_components/chat-rows";
import { EmptyState } from "../../../_components/empty-state";
import { orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";
import type { BotProfile } from "../../../_components/bot-profile";
import { ChatTasks, MessageTasks } from "../../../_components/tasks/chat-tasks";
import { Composer } from "./_components/composer";
import { ThreadFrame } from "./_components/thread-frame";
import { openBotProfile } from "./_components/open-bot-profile";
import { MarkRead } from "./_components/mark-read";

/** Head metadata for the chat route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("chat.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ with?: string; page?: string; new?: string }>;
};

/**
 * The organization's chat (ADR-0274, mockup 8 OChat): the conversation
 * the list column opened, with its messages and where to write; the
 * list itself, with an unread count on each chat, is the column's
 * (ADR-0276), and the page offers a new chat with a bot where none is
 * open: a chat is between a person and a bot (ADR-0321), so a group's or
 * a member's conversation is read and not written to. A person and a
 * bot are named and drawn alike, since only the administration screens
 * say which is which (ADR-0265).
 * Opening a conversation marks it read. A read the server refused or
 * never answered is said, never shown as an empty chat.
 */
export default async function ChatPage({ params, searchParams }: Params) {
  const t = translator(await readLocale());
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const open = query.with;
  const locale = await readLocale();

  const [chats, members, agents, bots, chatBots, groups, session, thread] =
    await Promise.all([
      lookupChats(org),
      lookupOrgMembers(org),
      lookupAgents(org),
      lookupRegisteredBots(org),
      lookupChatBots(org),
      lookupGroups(org),
      getSession(),
      open
        ? lookupChatMessages(org, open, query.page)
        : Promise.resolve(undefined),
    ]);
  const permissions = await checkPermissions(org, {
    post: { action: "iam:chat.post" },
  });
  // Who a task made from a message may be given to, where the server
  // holds tasks.
  const people =
    open && (await tasksServed()) ? await lookupCoworkPeople(org) : null;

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

  const { nameOf, candidates: startable } = chatNames({
    members,
    agents,
    bots,
    chatBots,
    groups,
  });
  const me = session.status === "signed-in" ? session.user.grn : null;

  const conversations = chats.data.conversations;
  // The open conversation may be on another page of the list, so what
  // is known of it is read where it is found; an unread count that is
  // not known is asked to be marked.
  const current = conversations.find((c) => c.with === open);
  const candidates = startable(me, new Set(conversations.map((c) => c.with)));

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("chat.title")}
        count={chats.data.unread > 0 ? chats.data.unread : undefined}
      />
      <div className="flex flex-col gap-6">
        <section
          aria-label={t("chat.messages")}
          className={cn("flex min-w-0 flex-col gap-4")}
        >
          {open === undefined || thread === undefined ? (
            candidates.length === 0 && conversations.length === 0 ? (
              // Nothing to open and nobody to start one with: one line,
              // and where a bot is made.
              <EmptyState
                icon={MessagesSquare}
                title={t("chat.nobody")}
                action={
                  <Button asChild>
                    <Link href={orgHref(org, "agents/new")}>
                      {t("agentPage.list.newBot")}
                    </Link>
                  </Button>
                }
              />
            ) : (
              <>
                {conversations.length > 0 && (
                  <EmptyState icon={MessagesSquare} title={t("chat.choose")} />
                )}
                <section
                  aria-label={t("chat.new")}
                  className="flex flex-col gap-1"
                >
                  <h2 className="px-3 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                    {t("chat.new")}
                  </h2>
                  {candidates.length === 0 ? (
                    <p className="px-3 text-sm text-muted-foreground">
                      {t("chat.nobody")}
                    </p>
                  ) : (
                    <ul
                      aria-label={t("chat.newTo")}
                      className="flex flex-col gap-1"
                    >
                      {candidates.map(({ grn, name, where }) => (
                        <ChatRow
                          key={grn}
                          org={org}
                          where={where}
                          chat={{
                            with: grn,
                            group: false,
                            name,
                            unread: 0,
                            last: null,
                          }}
                        />
                      ))}
                    </ul>
                  )}
                </section>
              </>
            )
          ) : thread.status === "unreachable" ? (
            <ApiUnreachable subject={t("chat.subject")} />
          ) : thread.status === "forbidden" ? (
            <RefusedRead subject={t("chat.subject")} />
          ) : (
            <Thread
              org={org}
              withGrn={open}
              group={isGrnOf(open, "group")}
              withBot={!isGrnOf(open, "group") && !isGrnOf(open, "user")}
              unread={current?.unread ?? 1}
              page={thread.data}
              pageToken={query.page}
              profile={
                !isGrnOf(open, "group") && !isGrnOf(open, "user")
                  ? await openBotProfile(org, open, nameOf(open), {
                      agents,
                      registered: bots,
                      chatBots,
                      t,
                    })
                  : null
              }
              mayPost={permissions.get("post") !== "denied"}
              nameOf={nameOf}
              me={me}
              people={people}
              locale={locale}
              t={t}
            />
          )}
        </section>
      </div>
    </div>
  );
}

/**
 * Whether a GRN names an IAM resource of the type: a group is
 * `grn:acme/iam/group/eng`, a member `grn:acme/iam/user/ada`.
 */
function isGrnOf(value: string, type: "group" | "user"): boolean {
  const [, service, kind] = value.split("/");
  return service === "iam" && kind === type;
}

function Thread({
  org,
  withGrn,
  group,
  withBot,
  unread,
  page,
  pageToken,
  mayPost,
  profile,
  nameOf,
  me,
  people,
  locale,
  t,
}: {
  org: string;
  withGrn: string;
  group: boolean;
  /** Whether the other end is a bot, the one end a member writes to. */
  withBot: boolean;
  unread: number;
  page: ChatMessages;
  /** The token this page was read with, for a way back to the latest. */
  pageToken: string | undefined;
  /** The open bot's profile, which its name in the header opens. */
  profile: BotProfile | null;
  /** Whether the caller's own `iam:chat.post` is not denied. */
  mayPost: boolean;
  nameOf: (grn: string) => string;
  me: string | null;
  /** Null where messages are given no tasks. */
  people: CoworkPerson[] | null;
  locale: Awaited<ReturnType<typeof readLocale>>;
  t: ReturnType<typeof translator>;
}) {
  const name = nameOf(withGrn);
  const messages = page.messages;
  const thread = (token?: string) =>
    `${orgHref(org, "chat")}?${new URLSearchParams({
      with: withGrn,
      ...(token ? { page: token } : {}),
    })}`;
  const tasked = (list: React.ReactNode) =>
    people && me ? (
      <ChatTasks
        // Another conversation keeps its own.
        key={withGrn}
        org={org}
        person={me}
        withGrn={withGrn}
        people={people}
      >
        {list}
      </ChatTasks>
    ) : (
      list
    );
  return (
    <ThreadFrame
      // Another conversation starts with its profile closed.
      key={withGrn}
      name={name}
      heading={group ? `#${name}` : name}
      caption={group ? t("chat.group") : null}
      mark={group ? "team" : withBot ? "agent" : "person"}
      profile={profile}
    >
      {page.nextPageToken && (
        <Link href={thread(page.nextPageToken)} className="text-sm underline">
          {t("chat.older")}
        </Link>
      )}
      {messages.length === 0 ? (
        <p className="py-6 text-sm text-muted-foreground">
          {t("chat.noMessages")}
        </p>
      ) : (
        tasked(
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
                  <div className="wrap-anywhere">
                    <Markdown text={message.body} />
                  </div>
                  <MessageTasks id={message.id} body={message.body} />
                </div>
              </li>
            ))}
          </ol>,
        )
      )}
      {pageToken && (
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
      {!withBot ? (
        <p className="text-sm text-muted-foreground">{t("chat.botsOnly")}</p>
      ) : !page.canPost ? (
        <p className="text-sm text-muted-foreground">
          {t("chat.closed", { name })}
        </p>
      ) : (
        mayPost && (
          <Composer
            org={org}
            to={withGrn}
            placeholder={t("chat.messageTo", { name })}
          />
        )
      )}
    </ThreadFrame>
  );
}
