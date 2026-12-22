import { MessagesSquare } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";
import { unstable_rethrow } from "next/navigation";

import { Markdown } from "@/components/markdown";
import { getSession } from "@/features/auth";
import {
  lacksModel,
  lookupAgents,
  lookupChatBots,
  lookupChatMessages,
  lookupChats,
  lookupCoworkPeople,
  lookupGroups,
  lookupOrgMembers,
  lookupRegisteredBots,
  slugFromGrn,
  tasksServed,
  type ChatMessages,
  type CoworkPerson,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";
import { Button } from "@garam/design/ui/button";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { chatKind } from "../../../_components/chat-kind";
import { ChatList } from "../../../_components/chat-list";
import { chatNames } from "../../../_components/chat-names";
import { CandidateRow, type ReadAt } from "../../../_components/chat-rows";
import { EmptyState } from "../../../_components/empty-state";
import { orgHref } from "../../../_components/navigation";
import { shellChats } from "../../../_components/read-chats";
import { RefusedRead } from "../../../_components/refused-read";
import { ChatTasks } from "../../../_components/tasks/chat-tasks";
import { ANSWER_MS } from "./_components/answer-wait";
import { Composer } from "./_components/composer";
import { KeepFresh } from "./_components/keep-fresh";
import { KeepThread, type Drawn } from "./_components/keep-thread";
import { MarkRead } from "./_components/mark-read";
import { openBot, type OpenBot } from "./_components/open-bot-profile";
import { ThreadFrame } from "./_components/thread-frame";
import { ThreadScroll } from "./_components/thread-scroll";
import { Transcript } from "./_components/transcript";
import { Unanswered } from "./_components/unanswered";

/** Head metadata for the chat route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("chat.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<Query>;
};

type Query = { with?: string; page?: string; new?: string };

/** The page as it was read, and how much of it was. */
type Drawing = { page: React.ReactElement; drawn: Drawn; latest: string };

type Translate = ReturnType<typeof translator>;

/**
 * The organization's chat (ADR-0274): the conversation the menu's list
 * opened, with its messages and where to write, over the whole pane. A
 * chat is between a person and a bot (ADR-0321), so a group's or a
 * member's conversation is read and not written to. With none open it
 * asks to choose one, or offers the bots to start one with where there
 * is none or a new one was asked for; a phone, which has no menu on
 * screen, shows the list itself (ADR-0276).
 * Opening a conversation marks it read. A read the server refused or
 * never answered is said, never shown as an empty chat. A conversation
 * is read again while it is open, so one already on show outlives a
 * read that failed (`KeepThread`).
 */
export default async function ChatPage({ params, searchParams }: Params) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  if (query.with === undefined) return (await drawChat(org, query)).page;
  const { page, ...read } = await drawChat(org, query).catch(
    (error: unknown) => {
      // A redirect or a missing organization is an answer.
      unstable_rethrow(error);
      console.error(error);
      const failure = Promise.reject<never>(error);
      // Read in the browser, and only where nothing is on show.
      failure.catch(() => {});
      return { page: null, drawn: "failed" as const, latest: "", failure };
    },
  );
  return (
    <KeepThread key={query.with} {...read}>
      {page}
    </KeepThread>
  );
}

async function drawChat(org: string, query: Query): Promise<Drawing> {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const open = query.with;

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
  const { nameOf, candidates: startable } = chatNames({
    members,
    agents,
    bots,
    chatBots,
    groups,
  });
  const read = readNow(timeZone);

  const whole = (page: React.ReactElement): Drawing => ({
    page,
    drawn: "whole",
    latest: "",
  });
  // An open conversation is drawn without the list, which is not on it.
  if (
    chats.status === "forbidden" ||
    (chats.status === "unreachable" && thread?.status !== "ok")
  ) {
    return {
      ...whole(
        <Pane t={t} title={t("chat.title")}>
          <Failed status={chats.status} t={t} />
        </Pane>,
      ),
      drawn: chats.status === "unreachable" ? "failed" : "whole",
    };
  }
  const me = session.status === "signed-in" ? session.user.grn : null;
  const listed =
    chats.status === "ok" ? chats.data : { conversations: [], unread: 0 };
  const conversations = listed.conversations;

  if (open === undefined || thread === undefined) {
    const candidates = startable(me, new Set(conversations.map((c) => c.with)));
    const newChat = orgHref(org, "chat?new=1");
    if (candidates.length === 0 && conversations.length === 0) {
      // Nothing to open and nobody to start one with: one line, and
      // where a bot is made.
      return whole(
        <Pane t={t} title={t("chat.title")}>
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
        </Pane>,
      );
    }
    if (query.new !== undefined || conversations.length === 0) {
      return whole(
        <Pane t={t}>
          <section
            aria-label={t("chat.new")}
            className="mx-auto flex w-full max-w-190 flex-col gap-3 px-6 py-6 max-md:px-2 max-md:py-3"
          >
            <h1 className="px-3 text-base font-semibold">{t("chat.new")}</h1>
            {candidates.length === 0 ? (
              <p className="px-3 text-sm text-muted-foreground">
                {t("chat.nobody")}
              </p>
            ) : (
              <ul aria-label={t("chat.newTo")} className="flex flex-col">
                {candidates.map((candidate) => (
                  <CandidateRow key={candidate.grn} org={org} {...candidate} />
                ))}
              </ul>
            )}
          </section>
        </Pane>,
      );
    }
    return whole(
      <Pane t={t} title={t("chat.title")}>
        <div className="md:hidden">
          <ChatList
            org={org}
            chats={shellChats(listed, nameOf)}
            preview={read}
          />
        </div>
        <div className="flex flex-1 flex-col max-md:hidden">
          <EmptyState
            icon={MessagesSquare}
            title={t("chat.choose")}
            action={
              candidates.length > 0 && (
                <Button asChild variant="outline">
                  <Link href={newChat}>{t("chat.new")}</Link>
                </Button>
              )
            }
          />
        </div>
      </Pane>,
    );
  }

  const kind = chatKind(open);
  const [bot, permissions, people] = await Promise.all([
    kind === "agent"
      ? openBot(org, open, nameOf(open), {
          agents,
          registered: bots,
          chatBots,
          t,
        })
      : null,
    checkPermissions(org, { post: { action: "iam:chat.post" } }),
    // Who a task made from a message may be given to, where the server
    // holds tasks.
    tasksServed().then((served) => (served ? lookupCoworkPeople(org) : null)),
  ]);
  const frame = {
    org,
    grn: open,
    name: nameOf(open),
    caption: kind === "team" ? t("chat.group") : null,
    profile: bot?.profile ?? null,
  };
  if (thread.status !== "ok") {
    return {
      ...whole(
        <Pane t={t} thread>
          <ThreadFrame key={open} {...frame}>
            <Failed status={thread.status} t={t} />
          </ThreadFrame>
        </Pane>,
      ),
      drawn: thread.status === "unreachable" ? "failed" : "whole",
    };
  }
  // The caller's last word, where the bot has not answered it.
  const last = thread.data.messages.at(-1);
  const asked =
    kind === "agent" &&
    thread.data.canPost &&
    !query.page &&
    last?.sender === me
      ? last
      : undefined;
  const declared =
    chatBots.status === "ok"
      ? chatBots.data.find((candidate) => candidate.grn === open)
      : undefined;
  const noModel =
    asked !== undefined && declared !== undefined
      ? await lacksModel(org, declared.instance, slugFromGrn(open))
      : false;
  const page = (
    <Pane t={t} thread>
      <Thread
        asked={asked}
        noModel={noModel}
        frame={frame}
        bot={bot}
        withBot={kind === "agent"}
        // The open conversation may be on another page of the list; an
        // unread count that is not known is asked to be marked.
        unread={conversations.find((c) => c.with === open)?.unread ?? 1}
        page={thread.data}
        pageToken={query.page}
        mayPost={permissions.get("post") !== "denied"}
        // The bot's own page, where the organization's records hold it.
        settingsHref={
          agents.status === "ok" && agents.data.some((a) => a.grn === open)
            ? orgHref(org, `agents/${slugFromGrn(open)}`)
            : null
        }
        nameOf={nameOf}
        me={me}
        people={people}
        read={read}
        t={t}
      />
    </Pane>
  );
  // Without the session nobody's words are known to be the reader's.
  const failed = session.status === "unreachable";
  const missed =
    [chats, members, agents, bots, chatBots, groups].some(
      (list) => list.status === "unreachable",
    ) || bot?.read === false;
  return {
    page,
    drawn: failed ? "failed" : missed ? "partial" : "whole",
    latest: last?.id ?? "",
  };
}

/** What the page's times are read against, as it is drawn. */
function readNow(timeZone: string): ReadAt {
  return { now: new Date().toISOString(), timeZone };
}

/**
 * The chat's pane: the window's height, less a phone's top bar where no
 * conversation is open to take its place, so nothing but what is inside
 * it scrolls.
 */
function Pane({
  title,
  thread = false,
  children,
  t,
}: {
  /** The page's title, for a screen that shows none. */
  title?: string;
  thread?: boolean;
  children: React.ReactNode;
  t: Translate;
}) {
  return (
    <section
      aria-label={t("chat.messages")}
      data-fill
      data-thread={thread ? "" : undefined}
      className="flex h-[calc(100dvh-var(--spacing-topbar))] min-h-0 flex-col overflow-y-auto data-thread:h-dvh md:h-dvh"
    >
      {title && <h1 className="sr-only">{title}</h1>}
      {children}
    </section>
  );
}

/** A read the server refused, or never answered. */
function Failed({
  status,
  t,
}: {
  status: "unreachable" | "forbidden";
  t: Translate;
}) {
  return (
    <div className="mx-auto w-full max-w-190 px-6 py-6 max-md:px-4">
      {status === "unreachable" ? (
        <ApiUnreachable subject={t("chat.subject")} />
      ) : (
        <RefusedRead subject={t("chat.subject")} />
      )}
    </div>
  );
}

function Thread({
  frame,
  bot,
  withBot,
  asked,
  noModel,
  unread,
  page,
  pageToken,
  mayPost,
  settingsHref,
  nameOf,
  me,
  people,
  read,
  t,
}: {
  frame: Omit<React.ComponentProps<typeof ThreadFrame>, "children" | "foot">;
  /** The open bot, where a list names it. */
  bot: OpenBot | null;
  /** Whether the other end is a bot, the one end a member writes to. */
  withBot: boolean;
  /** The caller's last message, where it has no answer. */
  asked: ChatMessages["messages"][number] | undefined;
  /** Whether the bot is declared with no way to a model. */
  noModel: boolean;
  unread: number;
  page: ChatMessages;
  /** The token this page was read with, for a way back to the latest. */
  pageToken: string | undefined;
  /** Whether the caller's own `iam:chat.post` is not denied. */
  mayPost: boolean;
  settingsHref: string | null;
  nameOf: (grn: string) => string;
  me: string | null;
  /** Null where messages are given no tasks. */
  people: CoworkPerson[] | null;
  read: ReadAt;
  t: Translate;
}) {
  const { org, grn, name } = frame;
  const messages = page.messages;
  const last = messages.at(-1);
  const thread = (token?: string) =>
    `${orgHref(org, "chat")}?${new URLSearchParams({
      with: grn,
      ...(token ? { page: token } : {}),
    })}`;
  const canPost = withBot && page.canPost && mayPost;

  const working = bot?.answers === true && !noModel;
  const waited = asked ? Date.parse(read.now) - Date.parse(asked.sentAt) : null;

  const transcript = (
    <Transcript
      read={read}
      messages={messages.map((message) => ({
        id: message.id,
        sender: message.sender,
        name: nameOf(message.sender),
        mine: message.sender === me,
        sentAt: message.sentAt,
        text: message.body,
        body: <Markdown text={message.body} />,
      }))}
    />
  );
  return (
    <ThreadFrame
      // Another conversation starts with its profile closed.
      key={grn}
      {...frame}
      foot={
        canPost ? (
          <Composer
            org={org}
            to={grn}
            placeholder={t("chat.messageTo", { name })}
          />
        ) : (
          <p className="rounded-xl bg-muted px-4 py-3 text-sm text-muted-foreground">
            {!withBot
              ? t("chat.botsOnly")
              : page.canPost
                ? t("chat.readOnly")
                : t("chat.closed", { name })}
          </p>
        )
      }
    >
      <ThreadScroll
        key={pageToken ?? ""}
        latest={last?.id ?? ""}
        mine={last !== undefined && last.sender === me}
      >
        {page.nextPageToken && (
          <Button asChild variant="ghost" size="sm" className="self-center">
            <Link href={thread(page.nextPageToken)}>{t("chat.older")}</Link>
          </Button>
        )}
        {messages.length === 0 ? (
          <p className="m-auto text-sm text-muted-foreground">
            {t("chat.noMessages")}
          </p>
        ) : people && me ? (
          <ChatTasks org={org} person={me} withGrn={grn} people={people}>
            {transcript}
          </ChatTasks>
        ) : (
          transcript
        )}
        {asked && (
          <Unanswered
            key={asked.id}
            org={org}
            to={grn}
            name={name}
            body={asked.body}
            sentAt={asked.sentAt}
            now={read.now}
            working={working}
            reason={noModel ? t("chat.noModel") : (bot?.trouble ?? null)}
            settingsHref={noModel ? settingsHref : null}
            mayPost={mayPost}
          />
        )}
        {pageToken && (
          <Button asChild variant="ghost" size="sm" className="self-center">
            <Link href={thread()}>{t("chat.latest")}</Link>
          </Button>
        )}
      </ThreadScroll>
      <MarkRead
        org={org}
        withGrn={grn}
        unread={unread}
        latest={last?.id ?? ""}
      />
      <KeepFresh
        org={org}
        withGrn={grn}
        latest={pageToken ? null : (last?.id ?? "")}
        waited={waited}
        awaiting={waited !== null && working && waited < ANSWER_MS}
      />
    </ThreadFrame>
  );
}
