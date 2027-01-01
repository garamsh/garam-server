import { MessagesSquare } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { Markdown } from "@garam/design/components/markdown";
import { getSession } from "@/features/auth";
import {
  lacksModel,
  lookupChatCards,
  lookupAgents,
  lookupChatBots,
  lookupChatMessages,
  lookupMyChats,
  lookupCoworkPeople,
  lookupGroups,
  lookupOrgMembers,
  lookupRegisteredBots,
  slugFromGrn,
  tasksServed,
  type ChatCard,
  type ChatMessages,
  type MyChatList,
  type CoworkPerson,
  type RefusableRead,
} from "@/features/orgs";
import { GaramApiError, GaramUnreachableError } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { logReadFailure } from "@/lib/log-read-failure";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";
import { BotsEmpty } from "@garam/design/bots/empty.tsx";
import { Button } from "@garam/design/ui/button";

import { answered } from "../../../_components/answered";
import { KeptScreen } from "../../../_components/last-read";
import { chatAbout } from "../../../_components/last-read-about";
import { Refused } from "../../../_components/loss";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { chatKind, chatTitle } from "../../../_components/chat-kind";
import { ChatList } from "../../../_components/chat-list";
import { chatNames } from "../../../_components/chat-names";
import { UnreadLine } from "../../../_components/unread-line";
import { CandidateRow, type ReadAt } from "../../../_components/chat-rows";
import { EmptyState } from "../../../_components/empty-state";
import { chatHref, orgHref } from "../../../_components/navigation";
import { readable, settle, shellChats } from "../../../_components/read-chats";
import { RefusedRead } from "../../../_components/refused-read";
import { ScreenPage } from "../../../_components/screen-page";
import { SearchButton } from "../../../_components/search-button";
import { ChatTasks } from "../../../_components/tasks/chat-tasks";
import { ANSWER_MS } from "./_components/answer-wait";
import { ChatNotRead } from "./_components/chat-not-read";
import { Composer } from "./_components/composer";
import { Failed as TaskFailed, failedSaid } from "./_components/failed";
import { placeCards } from "./_components/place-cards";
import { KeepFresh } from "./_components/keep-fresh";
import {
  ConnectionLost,
  KeepThread,
  type Drawn,
} from "./_components/keep-thread";
import { MarkRead } from "./_components/mark-read";
import { NewChat } from "./_components/new-chat";
import { openBot, type OpenBot } from "./_components/open-bot-profile";
import { outcomes, type Outcome } from "./_components/outcomes";
import { ThreadFrame } from "./_components/thread-frame";
import { ThreadScroll } from "./_components/thread-scroll";
import { ReplyKeeper } from "./_components/reply";
import { Transcript } from "./_components/transcript";
import { Unanswered } from "./_components/unanswered";
import { Remembered } from "../../../_components/remembered";
import { stamp } from "../../../_components/stamp";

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
type Drawing = {
  page: React.ReactElement;
  drawn: Drawn;
  latest: string;
  /** Why what the screen is of was not read, where it was not. */
  missed?: "unreachable" | "refused";
};

type Translate = ReturnType<typeof translator>;

/** How long the browser may draw the screen again from memory. */
export const unstable_dynamicStaleTime = 1800;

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
 * is read again while it is open, so one already on show outlives an
 * outage (`KeepThread`).
 */
export default async function ChatPage({ params, searchParams }: Params) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  async function again() {
    "use server";
    return answered(view(org, query));
  }
  return (
    <Remembered stamp={stamp()} again={again}>
      {await answered(view(org, query))}
    </Remembered>
  );
}

async function view(org: string, query: Query) {
  const { page, missed, ...read } = await drawChat(org, query);
  const again = new URLSearchParams(
    Object.entries({ with: query.with, page: query.page }).flatMap(
      ([name, value]) => (value === undefined ? [] : [[name, value]]),
    ),
  ).toString();
  return (
    <KeptScreen
      whole
      about={chatAbout(org, query.with, query.page)}
      failed={missed !== undefined}
      failure={
        missed === "unreachable" && (
          <ChatNotRead again={orgHref(org, again ? `chat?${again}` : "chat")} />
        )
      }
    >
      {query.with === undefined ? (
        page
      ) : (
        <KeepThread key={query.with} view={query.page ?? ""} {...read}>
          {page}
        </KeepThread>
      )}
    </KeptScreen>
  );
}

/** The page of the caller's chats, empty where it was not read. */
function listOf(read: Awaited<ReturnType<typeof lookupMyChats>>) {
  return read.status === "ok" ? read.data : { conversations: [], unread: 0 };
}

/** The session, a server error told as the outage it is. */
async function sessionOrOutage(): ReturnType<typeof getSession> {
  return (await getSession().catch(nullInOutage)) ?? { status: "unreachable" };
}

/** Null for a server that failed or never answered; throws the rest. */
function nullInOutage(error: unknown): null {
  const outage =
    error instanceof GaramUnreachableError ||
    (error instanceof GaramApiError && error.status >= 500);
  if (!outage) throw error;
  logReadFailure(error);
  return null;
}

async function drawChat(org: string, query: Query): Promise<Drawing> {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const open = query.with;

  const chatsRead = lookupMyChats();
  const [
    chats,
    listedChats,
    mine,
    members,
    agents,
    bots,
    chatBots,
    groups,
    session,
    thread,
    people,
  ] = await Promise.all([
    chatsRead,
    chatsRead.then((read) => readable(shellChats(listOf(read), timeZone))),
    // The caller's chats of every organization answer empty for one
    // whose chat they may not read, so this one is asked about.
    checkPermissions(org, {
      read: { action: "iam:chat.read" },
      post: { action: "iam:chat.post" },
      connect: { action: "iam:installation.create" },
    }),
    lookupOrgMembers(org),
    lookupAgents(org),
    lookupRegisteredBots(org),
    lookupChatBots(org),
    lookupGroups(org),
    sessionOrOutage(),
    open
      ? lookupChatMessages(org, open, query.page)
      : Promise.resolve(undefined),
    // Who a task made from a message may be given to, where the server
    // holds tasks.
    open
      ? tasksServed().then((served) =>
          served ? lookupCoworkPeople(org).catch(nullInOutage) : null,
        )
      : null,
  ]);
  const {
    nameOf,
    listed: listedName,
    candidates: startable,
  } = chatNames(t, {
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
  const forbidden =
    chats.status === "forbidden" || mine.get("read") === "denied";
  if (forbidden || (chats.status === "unreachable" && open === undefined)) {
    return {
      ...whole(
        <Pane title={t("chat.title")}>
          {forbidden && <Refused />}
          <Failed status={forbidden ? "forbidden" : "unreachable"} t={t} />
        </Pane>,
      ),
      missed: forbidden ? "refused" : "unreachable",
    };
  }
  const me = session.status === "signed-in" ? session.user.grn : null;
  const listed = listOf(chats);
  const conversations = listed.conversations.filter((c) => c.org === org);
  const candidates = startable(me);

  if (open === undefined || thread === undefined) {
    const newChat = orgHref(org, "chat?new=1");
    // None listed is none there only where every organization was read.
    const none =
      listed.conversations.length === 0 && listedChats.missed.length === 0;
    // Nobody to start with is only known where the bots were all read.
    const unread = [agents, bots, chatBots].some(
      (list) => list.status === "unreachable",
    );
    if (candidates.length === 0 && none && unread) {
      return {
        ...whole(
          <Pane title={t("chat.title")}>
            <div className="mx-auto w-full max-w-190 px-6 py-6 max-md:px-4">
              <UnreadLine
                words={t("chat.botsUnread")}
                retry={t("shared.tryAgain")}
                again={orgHref(org, "chat")}
              />
            </div>
          </Pane>,
        ),
        drawn: "partial",
      };
    }
    if (candidates.length === 0 && none) {
      // Nothing to open and nobody to start one with: one line, and
      // where a bot is made.
      return whole(
        <ScreenPage title={t("chat.title")}>
          <BotsEmpty
            line={t("chat.nobody")}
            action={
              <Button asChild variant="outline">
                <Link href={orgHref(org, "agents/new")}>
                  {t("agentPage.list.newBot")}
                </Link>
              </Button>
            }
          />
        </ScreenPage>,
      );
    }
    const dialog = query.new !== undefined && (
      <NewChat org={org} candidates={candidates} back={orgHref(org, "chat")} />
    );
    // With no chat at all there is nothing for a dialog to lie over, so
    // the pane lists the bots however the page was asked for.
    if (none) {
      return whole(
        <Pane>
          <section
            aria-label={t("chat.new")}
            className="mx-auto flex w-full max-w-190 flex-col gap-3 px-6 py-6 max-md:px-2 max-md:py-3"
          >
            <h1 className="px-3 text-base font-semibold">{t("chat.new")}</h1>
            <ul aria-label={t("chat.newTo")} className="flex flex-col">
              {candidates.map((candidate) => (
                <CandidateRow key={candidate.grn} org={org} {...candidate} />
              ))}
            </ul>
          </section>
        </Pane>,
      );
    }
    return whole(
      <Pane title={t("chat.title")}>
        <div className="md:hidden">
          <div className="pt-2">
            <SearchButton />
          </div>
          <ChatList org={org} me={me} chats={listedChats} preview />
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
        {dialog}
      </Pane>,
    );
  }

  const kind = chatKind(open);
  const bot =
    kind === "agent"
      ? await openBot(org, open, nameOf(open), {
          agents,
          registered: bots,
          chatBots,
          t,
        })
      : null;
  const row = listedChats.rows.find((c) => c.org === org && c.with === open);
  // The list has the caller's own name for the chat, and the one a bot
  // that is gone had. A bot's identifier is never shown as its name.
  const name = row
    ? chatTitle(row, t)
    : kind !== "agent"
      ? nameOf(open)
      : (listedName(open) ?? t("chat.aBot"));
  // A chat on a later page of the list is looked for there while the page
  // is drawn. One nothing has been said in is new, and on no page.
  const later =
    !row &&
    kind === "agent" &&
    listed.nextPageToken !== undefined &&
    thread.status === "ok" &&
    thread.data.messages.length > 0
      ? settle(laterTitle(org, open, listed.nextPageToken, t))
      : undefined;
  const frame = {
    org,
    grn: open,
    me,
    name,
    later,
    caption: kind === "team" ? t("chat.group") : null,
    profile: bot?.profile ?? null,
    // Where the chat is on the first page, whose it is comes with it;
    // elsewhere it is still said which organization it is in.
    whose: row ?? organizationOf(org, listed),
  };
  // Without the session nobody's words are known to be the reader's.
  const page: RefusableRead<ChatMessages> =
    session.status === "unreachable" ? session : thread;
  const last = page.status === "ok" ? page.data.messages.at(-1) : undefined;
  const declared =
    chatBots.status === "ok"
      ? chatBots.data.find((candidate) => candidate.grn === open)
      : undefined;
  // Where each of the caller's messages the bot has not answered stands.
  const marks =
    kind === "agent" && page.status === "ok" && me !== null
      ? outcomes(
          page.data.messages,
          me,
          open,
          !query.page,
          declared !== undefined,
        )
      : new Map<string, Outcome>();
  // The newest of those an answer may still come to.
  const asked =
    page.status === "ok"
      ? page.data.messages.findLast((m) => marks.get(m.id) === "waiting")
      : undefined;
  const noModel =
    asked !== undefined && declared !== undefined
      ? await lacksModel(org, declared.instance, slugFromGrn(open))
      : false;
  // A card is asked of one person, in their chat with a bot.
  const oldest =
    page.status === "ok" ? page.data.messages[0]?.sentAt : undefined;
  const cards =
    kind === "agent" && oldest
      ? await lookupChatCards(org, open, oldest)
      : undefined;
  const drawing = (
    <Pane thread>
      <ReplyKeeper key={open}>
        <Thread
          marks={marks}
          asked={asked}
          noModel={noModel}
          cards={cards}
          frame={{
            ...frame,
            // Only an engine that suggests has anything to stop.
            suggest:
              declared?.ai?.engine === "claude-code" && page.status === "ok"
                ? page.data.suggest
                : undefined,
          }}
          bot={bot}
          withBot={kind === "agent"}
          left={
            kind === "person" &&
            members.status === "ok" &&
            !members.data.some((member) => member.userGrn === open)
          }
          // The open conversation may be on another page of the list; an
          // unread count that is not known is asked to be marked.
          unread={conversations.find((c) => c.with === open)?.unread ?? 1}
          page={page}
          pageToken={query.page}
          mayPost={mine.get("post") !== "denied"}
          mayConnect={mine.get("connect") === "allowed"}
          // The bot's own page, where the organization's records hold it.
          settingsHref={
            agents.status === "ok" && agents.data.some((a) => a.grn === open)
              ? orgHref(org, `agents/${slugFromGrn(open)}`)
              : null
          }
          nameOf={(grn) => (grn === open ? name : nameOf(grn))}
          me={me}
          people={people}
          read={read}
          t={t}
        />
      </ReplyKeeper>
      {query.new !== undefined && (
        <NewChat org={org} candidates={candidates} back={chatHref(org, open)} />
      )}
    </Pane>
  );
  const missed =
    [chats, members, agents, bots, chatBots, groups].some(
      (list) => list.status === "unreachable",
    ) ||
    bot?.read === false ||
    cards?.status === "unreachable";
  return {
    page: drawing,
    drawn:
      page.status === "unreachable" ? "failed" : missed ? "partial" : "whole",
    latest: last?.id ?? "",
    missed:
      page.status === "ok"
        ? undefined
        : page.status === "unreachable"
          ? "unreachable"
          : "refused",
  };
}

/**
 * What the list calls the chat with `open` where it is on a page after
 * the first, or null where no page holds it or one was not read.
 */
async function laterTitle(
  org: string,
  open: string,
  token: string | undefined,
  t: Translate,
): Promise<string | null> {
  while (token !== undefined) {
    const read = await lookupMyChats(token);
    if (read.status !== "ok") return null;
    const page = shellChats(read.data, "UTC");
    const row = page.rows.find((c) => c.org === org && c.with === open);
    if (row) return chatTitle(row, t);
    token = read.data.nextPageToken;
  }
  return null;
}

/** The organization a chat is in, where the list names it. */
function organizationOf(org: string, listed: MyChatList) {
  const orgName =
    listed.orgs?.find((one) => one.org === org)?.name ??
    listed.conversations.find((c) => c.org === org)?.orgName;
  return orgName === undefined
    ? undefined
    : { org, orgName, teams: [], moreTeams: 0 };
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
/** What the writer of the message `quoted` has a reply quote is called. */
function quotedName(
  quoted:
    { sender: string; again: boolean; quoted?: { sender: string } } | undefined,
  nameOf: (grn: string) => string,
) {
  const said = quoted?.again ? quoted.quoted : quoted;
  return said && nameOf(said.sender);
}

function Pane({
  title,
  thread = false,
  children,
}: {
  /** The page's title, for a screen that shows none. */
  title?: string;
  thread?: boolean;
  children: React.ReactNode;
}) {
  return (
    <section
      data-fill
      data-pinned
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
  left,
  marks,
  asked,
  noModel,
  cards,
  unread,
  page,
  pageToken,
  mayPost,
  mayConnect,
  settingsHref,
  nameOf,
  me,
  people,
  read,
  t,
}: {
  frame: Omit<
    React.ComponentProps<typeof ThreadFrame>,
    "children" | "foot" | "said" | "read"
  >;
  /** The open bot, where a list names it. */
  bot: OpenBot | null;
  /** Whether the other end is a bot, the one end a member writes to. */
  withBot: boolean;
  /** Whether the other end is a person who left the organization. */
  left: boolean;
  /** The caller's messages with no answer, by identifier. */
  marks: ReadonlyMap<string, Outcome>;
  /** The newest of them an answer may still come to. */
  asked: ChatMessages["messages"][number] | undefined;
  /** Whether the bot is declared with no way to a model. */
  noModel: boolean;
  /** The cards of this chat, where it may hold any. */
  cards: RefusableRead<ChatCard[]> | undefined;
  unread: number;
  page: RefusableRead<ChatMessages>;
  /** The token this page was read with, for a way back to the latest. */
  pageToken: string | undefined;
  /** Whether the caller's own `iam:chat.post` is not denied. */
  mayPost: boolean;
  /** Whether the caller may change what the organization connects. */
  mayConnect: boolean;
  settingsHref: string | null;
  nameOf: (grn: string) => string;
  me: string | null;
  /** Null where messages are given no tasks. */
  people: CoworkPerson[] | null;
  read: ReadAt;
  t: Translate;
}) {
  const { org, grn, name } = frame;
  const thread = (token?: string) =>
    orgHref(
      org,
      `chat?${new URLSearchParams({
        with: grn,
        ...(token ? { page: token } : {}),
      })}`,
    );
  const latest = page.status === "ok" ? page.data.messages.at(-1) : undefined;
  const composer = (
    <Composer
      key={grn}
      org={org}
      me={me}
      to={grn}
      placeholder={t("chat.messageTo", { name })}
      suggestion={
        // An older page is not where the chat stands.
        page.status === "ok" && !pageToken && latest && page.data.suggestion
          ? { of: latest.id, text: page.data.suggestion }
          : undefined
      }
    />
  );
  if (page.status !== "ok") {
    const down = page.status === "unreachable";
    return (
      <ThreadFrame
        key={grn}
        {...frame}
        said={withBot ? [] : undefined}
        read={read}
        // An older page that was not read keeps what is being written.
        foot={
          down &&
          pageToken &&
          withBot &&
          mayPost && (
            <>
              {/* Its place beside read messages, so it is not remounted. */}
              {null}
              {composer}
            </>
          )
        }
      >
        <div className="min-h-0 flex-1 overflow-y-auto">
          {page.status === "forbidden" && <Refused />}
          <Failed status={page.status} t={t} />
          {pageToken && (
            <p className="text-center">
              <Button asChild variant="ghost" size="sm">
                <Link href={thread()}>{t("chat.latest")}</Link>
              </Button>
            </p>
          )}
        </div>
        {down && (
          <KeepFresh
            org={org}
            withGrn={grn}
            latest={null}
            waited={null}
            awaiting={false}
          />
        )}
      </ThreadFrame>
    );
  }
  const { messages, nextPageToken } = page.data;
  const last = messages.at(-1);
  const canPost = withBot && page.data.canPost && mayPost;

  const working = bot?.answers === true && !noModel;
  const waited = asked ? Date.parse(read.now) - Date.parse(asked.sentAt) : null;

  // What stands under a message with no answer. The reason and the way to
  // the settings are of the bot as it is now, so they stand once, at the
  // newest message still waited for.
  const unanswered = (message: ChatMessages["messages"][number]) => {
    const mark = marks.get(message.id);
    if (mark === undefined) return null;
    const lost = mark === "lost";
    const newest = message.id === asked?.id;
    return (
      <Unanswered
        org={org}
        id={message.id}
        to={grn}
        name={name}
        body={message.body}
        sentAt={message.sentAt}
        now={read.now}
        working={working}
        lost={lost}
        quiet={!newest}
        reason={
          !newest ? null : noModel ? t("chat.noModel") : (bot?.trouble ?? null)
        }
        settingsHref={newest && noModel ? settingsHref : null}
        // A message of an older page stays as it is when sent again.
        mayPost={canPost && !pageToken}
      />
    );
  };

  // What a bot's task failed for, and its words where the message holds
  // only an English sentence of that.
  const failedOf = ({ failure }: ChatMessages["messages"][number]) => {
    const known = failedSaid(failure?.reason);
    return {
      line: known && (
        <TaskFailed failure={known} org={org} mayConnect={mayConnect} t={t} />
      ),
      text: known && failure?.alone ? t(known.said) : undefined,
    };
  };
  const placed = placeCards(
    cards?.status === "ok" ? cards.data : [],
    messages,
    grn,
  );
  const drawnBody = (message: ChatMessages["messages"][number]) => {
    const { line, text } = failedOf(message);
    return text !== undefined
      ? { text, body: line }
      : {
          text: message.body,
          body: (
            <Markdown copyLabel={t("shared.copyCode")} text={message.body} />
          ),
          failed: line,
        };
  };
  const transcript = (
    <Transcript
      read={read}
      // A chat of two says who the other is in its head.
      direct={chatKind(grn) !== "team"}
      replies={canPost}
      asker={name}
      messages={messages.map((message) => ({
        ...drawnBody(message),
        after: unanswered(message),
        cards: placed.get(message.id),
        id: message.id,
        sender: message.sender,
        name: nameOf(message.sender),
        mine: message.sender === me,
        sentAt: message.sentAt,
        repliedTo: message.repliedTo,
        quoted: message.quoted,
        quotedName: quotedName(message.quoted, nameOf),
      }))}
    />
  );
  return (
    <ThreadFrame
      // Another conversation starts with its profile closed.
      key={grn}
      {...frame}
      said={
        withBot
          ? messages.map((message) => ({
              id: message.id,
              sender: message.sender,
              sentAt: message.sentAt,
              text: failedOf(message).text ?? message.body,
            }))
          : undefined
      }
      read={read}
      foot={
        <>
          <ConnectionLost />
          {canPost ? (
            composer
          ) : (
            <p className="rounded-xl bg-muted px-4 py-3 text-sm text-muted-foreground">
              {!withBot && !left
                ? t("chat.botsOnly")
                : left || page.data.canPost
                  ? t("chat.readOnly")
                  : t("chat.closed", { name })}
            </p>
          )}
        </>
      }
    >
      <ThreadScroll
        key={pageToken ?? ""}
        latest={last?.id ?? ""}
        mine={last !== undefined && last.sender === me}
      >
        {nextPageToken && (
          <Button asChild variant="ghost" size="sm" className="self-center">
            <Link href={thread(nextPageToken)}>{t("chat.older")}</Link>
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
        {cards?.status === "unreachable" && (
          <p role="status" className="text-xs text-muted-foreground">
            {t("chat.cardsUnread")}
          </p>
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
