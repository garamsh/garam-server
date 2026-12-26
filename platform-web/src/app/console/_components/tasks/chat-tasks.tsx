"use client";

import {
  type CardRead,
  ChatTaskProvider,
  type ChatTaskPort,
  type ChatTaskCard,
} from "@garam/design/chat/tasks.tsx";
import { CoworkProvider, useEnv } from "@garam/design/cowork/env/env.tsx";
import type { Task } from "@garam/design/cowork/port/model.ts";
import {
  type ReactNode,
  useCallback,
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

export {
  MessageCards,
  MessageMenu,
  useMessageMenu,
} from "@garam/design/chat/tasks.tsx";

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
      <Kept org={org} person={person} other={withGrn}>
        {children}
      </Kept>
    </CoworkProvider>
  );
}

function Kept({
  org,
  person,
  other,
  children,
}: {
  org: string;
  person: string;
  other: string;
  children: ReactNode;
}) {
  const t = useTranslator();
  const timeZone = useTimeZone("UTC");
  // The task pages made from each message here.
  const [cards, setCards] = useState<Record<string, string[]>>({});
  const [unread, setUnread] = useState(false);
  useEffect(() => {
    // The browser's store is not there as the server draws the page.
    let current = true;
    void Promise.resolve().then(() => {
      if (!current) return;
      try {
        setCards(readCards(person, org));
      } catch {
        setUnread(true);
      }
    });
    return () => {
      current = false;
    };
  }, [person, org]);
  const tasks: ChatTaskPort<ChatTaskCard> = {
    cardsOf: (message) => (cards[message] ?? []).map((page) => ({ page })),
    named: true,
    made: async (message, { page }) => {
      setCards((was) => ({
        ...was,
        [message]: [...(was[message] ?? []), page],
      }));
      keepCard(person, org, message, page);
    },
    useRead: useCardRead,
    time: (at) => clockOf(at, timeZone),
  };
  return (
    <ChatTaskProvider
      other={other}
      port={tasks}
      unkept={unread}
      words={{
        actions: t("tasks.messageActions"),
        untitled: t("tasks.untitled"),
        plain: t("tasks.notTask"),
        make: t("cowork.task.task.make"),
        writing: t("cowork.task.task.writing"),
        shut: t("cowork.task.task.shut"),
        unread: t("cowork.task.task.unread"),
        stage: (stage) => t(`cowork.task.stage.${stage}`),
        assignedTo: (name) => t("cowork.task.task.assignedTo", { name }),
        draftsUnread: t("cowork.task.task.unread"),
        unkept: t("cowork.task.task.unkept"),
      }}
    >
      {children}
    </ChatTaskProvider>
  );
}

// Reads a card's task while the card is in sight.
function useCardRead({ page }: ChatTaskCard, visible: boolean) {
  const port = useEnv().tasks?.port;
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
  const known: CardRead = seen ?? (found.failure ? "unread" : undefined);
  return { seen: known, changed };
}
