"use client";

import { CoworkProvider, useEnv } from "@garam/design/cowork/env/env.tsx";
import type { Task, TaskDraft } from "@garam/design/cowork/port/model.ts";
import { refusalOf } from "@garam/design/cowork/port/port.ts";
import { cut, MAX_TITLE, taskOf } from "@garam/design/cowork/task/draft.ts";
import { usePartyName } from "@garam/design/cowork/task/party.tsx";
import { TaskChatCard } from "@garam/design/cowork/task/task-frame.tsx";
import { DraftWindow } from "@garam/design/cowork/task/draft-window.tsx";
import { TaskWindow } from "@garam/design/cowork/task/task-window.tsx";
import { useDrafts } from "@garam/design/cowork/task/use-drafts.ts";
import {
  refuseSending,
  sentAs,
  takeToSend,
} from "@garam/design/cowork/window/sending.ts";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { EllipsisIcon } from "lucide-react";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";

import type { CoworkPerson } from "@/features/orgs";
import { createCoworkPort, keepCard, readCards } from "@/features/orgs/actions";
import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf } from "@/lib/chat-time";
import { useTranslator } from "@/lib/messages/locale-context";

import { useCoworkEnv } from "../cowork/env";
import { useTaskComments } from "./task-comments";
import { useWebTasks } from "./task-env";
import { readTask } from "./task-pane";
import { usePolled } from "./use-polled";

/** How often a card in sight is read again. */
export const CARD_MS = 10_000;

const NONE: never[] = [];

interface Chat {
  org: string;
  person: string;
  /** The task pages made from each message here. */
  cards: Record<string, string[]>;
  made: (message: string, page: string) => void;
  drafts: ReturnType<typeof useDrafts>;
  /**
   * Whom the chat is with, whose tasks being written are kept together.
   */
  page: string;
  /** The draft whose window is open, and the element it opens from. */
  writing: Writing | undefined;
  write: (writing: Writing | undefined) => void;
}

type Writing = { id: string; on: HTMLElement };

const ChatContext = createContext<Chat | null>(null);

/**
 * The tasks of one chat (ADR-0377): a task is made from a message and
 * drawn under it as a card that opens the shared small window. The
 * chat keeps the message and the page's ID in this browser and reads
 * the task as it draws the card.
 */
export function ChatTasks({
  org,
  person,
  withGrn,
  people,
  children,
}: {
  org: string;
  /** The signed-in person's GRN. */
  person: string;
  withGrn: string;
  people: readonly CoworkPerson[];
  children: ReactNode;
}) {
  const port = useMemo(() => createCoworkPort(org, { timeZone: "UTC" }), [org]);
  const tasks = useWebTasks(org, person, port);
  const comments = useTaskComments(org, person, port);
  const extra = useMemo(() => ({ ...tasks, comments }), [tasks, comments]);
  const env = useCoworkEnv(people, NONE, undefined, extra);
  return (
    <CoworkProvider env={env}>
      <Kept org={org} person={person} page={`chat/${withGrn}`}>
        {children}
      </Kept>
    </CoworkProvider>
  );
}

function Kept({
  org,
  person,
  page,
  children,
}: {
  org: string;
  person: string;
  page: string;
  children: ReactNode;
}) {
  const t = useTranslator();
  const drafts = useDrafts(page);
  const [cards, setCards] = useState<Record<string, string[]>>({});
  const [unkept, setUnkept] = useState(false);
  useEffect(() => {
    // The browser's store is not there as the server draws the page.
    let current = true;
    void Promise.resolve().then(() => {
      if (!current) return;
      try {
        setCards(readCards(person, org));
      } catch {
        setUnkept(true);
      }
    });
    return () => {
      current = false;
    };
  }, [person, org]);
  const made = useCallback(
    (message: string, task: string) => {
      setCards((was) => ({
        ...was,
        [message]: [...(was[message] ?? []), task],
      }));
      try {
        // The task is made whatever this does; the card may be lost.
        keepCard(person, org, message, task);
      } catch {
        setUnkept(true);
      }
    },
    [person, org],
  );
  const [writing, write] = useState<Writing>();
  const chat = useMemo(
    () => ({ org, person, cards, made, drafts, page, writing, write }),
    [org, person, cards, made, drafts, page, writing],
  );
  return (
    <ChatContext.Provider value={chat}>
      {drafts.unread && (
        <p role="status" className="text-xs text-muted-foreground">
          {t("cowork.task.task.unread")}
        </p>
      )}
      {unkept && (
        <p role="status" className="text-xs text-muted-foreground">
          {t("cowork.task.task.unkept")}
        </p>
      )}
      {children}
    </ChatContext.Provider>
  );
}

const firstLine = (text: string) =>
  text
    .split("\n")
    .find((line) => line.trim() !== "")
    ?.trim() ?? "";

/**
 * Whether a message here has a menu: the chat is given tasks and who
 * writes them is known.
 */
export function useMessageMenu() {
  const chat = useContext(ChatContext);
  return !!chat && chat.drafts.writer !== undefined;
}

/** The ⋯ of one message, which says when it was sent and makes a task. */
export function MessageMenu(message: {
  id: string;
  body: string;
  sentAt: string;
}) {
  const chat = useContext(ChatContext);
  return chat && <MenuOf chat={chat} {...message} />;
}

function MenuOf({
  chat,
  id,
  body,
  sentAt,
}: {
  chat: Chat;
  id: string;
  body: string;
  sentAt: string;
}) {
  const t = useTranslator();
  const env = useEnv();
  const timeZone = useTimeZone("UTC");
  const { drafts } = chat;
  const [button, setButton] = useState<HTMLButtonElement | null>(null);
  // A task is made by someone known: who is signed in.
  const writer = env.viewer === "" ? undefined : drafts.writer;
  const written = drafts.drafts.find((d) => d.after.id === id);
  if (!writer) return null;

  const start = () => {
    if (!button) return;
    const draft = written ?? {
      id: crypto.randomUUID(),
      writer,
      page: chat.page,
      after: { id, text: "", at: 0 },
      title: cut(firstLine(body), MAX_TITLE),
      assignee: env.viewer,
      text: body,
      buttons: [],
    };
    drafts.keep(draft);
    chat.write({ id: draft.id, on: button });
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          ref={setButton}
          data-more
          variant="ghost"
          size="icon-sm"
          aria-label={t("tasks.messageActions")}
          title={t("tasks.messageActions")}
          className="touch:size-11"
        >
          <EllipsisIcon aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-auto min-w-44">
        <DropdownMenuLabel>{clockOf(sentAt, timeZone)}</DropdownMenuLabel>
        <DropdownMenuItem onSelect={start}>
          {t(written ? "cowork.task.task.writing" : "cowork.task.task.make")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * The cards of the tasks made from one message, and the window a task of
 * it is written in. Nothing where the chat is given no tasks.
 */
export function MessageCards({ id }: { id: string }) {
  const chat = useContext(ChatContext);
  return chat && <CardsOf chat={chat} id={id} />;
}

function CardsOf({ chat, id }: { chat: Chat; id: string }) {
  const port = useEnv().tasks?.port;
  const { drafts, writing } = chat;
  const written = drafts.drafts.find((d) => d.after.id === id);

  const send = async (draft: TaskDraft) => {
    if (!port || !takeToSend(draft.id)) return;
    try {
      const task = await port.createTask({
        ...taskOf(draft),
        parent: "",
        origin: `chat/${draft.after.id}`,
      });
      sentAs(draft.id, task.page);
      chat.made(draft.after.id, task.page);
      drafts.drop(draft.id);
      chat.write(undefined);
    } catch (error) {
      refuseSending(draft.id, refusalOf(error));
    }
  };

  return (
    <>
      {chat.cards[id]?.map((page) => (
        <TaskCard key={page} page={page} />
      ))}
      {written && writing?.id === written.id && (
        <DraftWindow
          draft={written}
          opener={{ element: writing.on }}
          keep={drafts.keep}
          discard={() => {
            drafts.drop(written.id);
            chat.write(undefined);
          }}
          send={send}
          sending={drafts.sending.has(written.id)}
          failed={drafts.refused.get(written.id)}
          unkept={drafts.unkept.has(written.id)}
          close={() => chat.write(undefined)}
        />
      )}
    </>
  );
}

// Whether any of the element is on the screen.
function useVisible(element: Element | null) {
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    if (!element) return;
    const watch = new IntersectionObserver((entries) =>
      setVisible(entries.some((entry) => entry.isIntersecting)),
    );
    watch.observe(element);
    return () => watch.disconnect();
  }, [element]);
  return visible;
}

function TaskCard({ page }: { page: string }) {
  const t = useTranslator();
  const port = useEnv().tasks?.port;
  const [open, setOpen] = useState<HTMLElement>();
  const [button, setButton] = useState<HTMLButtonElement | null>(null);
  const visible = useVisible(button);
  // No title or stage is shown of one the person may no longer open or
  // that is a task no more. A read that failed otherwise leaves what
  // was read before.
  const read = useCallback(() => readTask(port!, page), [port, page]);
  const found = usePolled(visible && port ? read : null, CARD_MS);
  // What was read stays while the card is out of sight.
  const [seen, setSeen] = useState<Task | "shut" | "plain">();
  if (found.data && found.data !== seen) setSeen(found.data);
  // The window reads the task again whenever this changes identity.
  const { refresh } = found;
  const changed = useCallback(() => refresh(), [refresh]);
  const task = typeof seen === "object" ? seen : undefined;
  const called = usePartyName();
  const assignee = task && called(task.assignee);
  return (
    <>
      <TaskChatCard
        ref={setButton}
        onClick={(event) => {
          if (seen === "plain") port?.openTask(page);
          else setOpen(event.currentTarget);
        }}
        stage={task?.stage}
        title={
          task
            ? task.title || t("tasks.untitled")
            : seen
              ? t(seen === "plain" ? "tasks.notTask" : "cowork.task.task.shut")
              : found.failure
                ? t("cowork.task.task.unread")
                : "…"
        }
        state={task && t(`cowork.task.stage.${task.stage}`)}
        who={
          task && assignee
            ? {
                id: task.assignee.id,
                called: assignee,
                line: t("cowork.task.task.assignedTo", { name: assignee }),
              }
            : undefined
        }
      />
      {/* Its window closes as the page stops being a task. */}
      {open && seen !== "plain" && (
        <TaskWindow
          page={page}
          opener={{ element: open }}
          close={() => setOpen(undefined)}
          changed={changed}
        />
      )}
    </>
  );
}
