"use client";

import {
  InboxDoneLabel,
  inboxDone,
  InboxGroupHeading,
  InboxHeading,
  InboxInitial,
  inboxRow,
  InboxRowBody,
  InboxRule,
  inboxSegment,
  inboxSegments,
  inboxSegmentTab,
} from "@garam/design/components/inbox";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import type { Task } from "@garam/design/cowork/port/model.ts";
import { StageIcon } from "@garam/design/cowork/task/stage.tsx";
import { Button } from "@garam/design/ui/button";
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@garam/design/ui/tabs";
import { useCallback, useEffect, useRef, useState } from "react";

import {
  answered,
  listMyDoneTasks,
  listMyTasks,
  taskModel,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { UnreadLine } from "../unread-line";
import { merged, type Missed, readEveryOrg, without } from "./every-org";
import { Notices, useNotices } from "./notices";
import { partyOf } from "./party";
import { RowsLoading } from "./rows-loading";
import { TaskPane } from "./task-pane";
import { usePolled } from "./use-polled";
import { When } from "./when";

/** How often the lists are read again. */
export const INBOX_MS = 10_000;

// Below this width the list and the open task take each other's place.
const narrow = () => !window.matchMedia("(min-width: 768px)").matches;

const taskKey = (task: Task) => `${task.org}/${task.page}`;

// The order the server answers the open tasks in: by stage, the latest
// move first within one.
const STAGES = ["yours", "delivered", "doing", "waiting", "done"];
const byStage = (a: Task, b: Task) =>
  STAGES.indexOf(a.stage) - STAGES.indexOf(b.stage) || b.last.at - a.last.at;
const byDone = (a: Task, b: Task) => (b.doneAt ?? 0) - (a.doneAt ?? 0);

const openPage = (token?: string, org?: string) =>
  answered(listMyTasks(token, org));
const donePage = (token?: string, org?: string) =>
  answered(listMyDoneTasks(token, org));

type Open = Awaited<ReturnType<typeof readOpen>>;

// Every open task, a page after another: what the person's turn is must
// not sit behind a button. `early` is given the first page where more
// follow: pages come in the list's own order, so later rows go below.
async function readOpen(
  asked: ReadonlySet<string>,
  early: (first: Open) => void,
): Promise<{
  tasks: Task[];
  counts: Awaited<ReturnType<typeof openPage>>["counts"];
  missed: Missed[];
}> {
  const page = async (token?: string, org?: string) => {
    const read = await openPage(token, org);
    if (
      token === undefined &&
      org === undefined &&
      read.nextPageToken !== undefined
    ) {
      early({
        tasks: read.tasks.map(taskModel),
        counts: read.counts,
        missed: without(read),
      });
    }
    return read;
  };
  const read = await readEveryOrg(page, Infinity, asked);
  const tasks = merged(
    read.pages.flatMap((page) => page.tasks.map(taskModel)),
    read.alone.flatMap((part) =>
      part.pages.flatMap((page) => page.tasks.map(taskModel)),
    ),
    taskKey,
    byStage,
    read.gapped,
  );
  const counts = { ...read.pages[read.pages.length - 1].counts };
  for (const part of read.alone) {
    const of = part.pages[part.pages.length - 1].counts;
    for (const stage of Object.keys(counts) as (keyof typeof counts)[])
      counts[stage] += of[stage];
  }
  return { tasks, counts, missed: read.missed };
}

/** The done tasks, as many pages of them as were asked for. */
function useDone(pages: number, asked: ReadonlySet<string>) {
  const read = useCallback(async () => {
    const read = await readEveryOrg(donePage, pages, asked);
    const tasks = merged(
      read.pages.flatMap((page) => page.tasks.map(taskModel)),
      read.alone.flatMap((part) =>
        part.pages.flatMap((page) => page.tasks.map(taskModel)),
      ),
      taskKey,
      byDone,
      read.gapped,
    );
    return { tasks, more: read.more, missed: read.missed };
  }, [pages, asked]);
  const polled = usePolled(pages > 0 ? read : null, INBOX_MS);
  // The rows there stay while a longer list is on its way.
  const [kept, setKept] = useState(polled.data);
  if (polled.data && polled.data !== kept) setKept(polled.data);
  return {
    data: polled.data ?? kept,
    failure: polled.failure,
    refresh: polled.refresh,
  };
}

/**
 * The person's Inbox (ADR-0377): the tasks and the notices of every
 * organization. `children` is the organization's mail, listed under the
 * notices.
 */
export function Inbox({
  person,
  initialTab,
  children,
}: {
  /** The signed-in person's GRN. */
  person: string;
  initialTab: "tasks" | "notices";
  children: React.ReactNode;
}) {
  const t = useTranslator();
  const [tab, setTab] = useState<string>(initialTab);
  // The organizations asked for again: held rather than state, so that
  // asking starts no read over and the rows there stay.
  const [asked] = useState(() => new Set<string>());
  // Drawn until the first read has every page.
  const [first, setFirst] = useState<Open>();
  const readTasks = useCallback(() => readOpen(asked, setFirst), [asked]);
  const open = usePolled(readTasks, INBOX_MS);
  const tasks = open.data ?? first;
  const notices = useNotices(INBOX_MS, asked);
  const [selected, setSelected] = useState<Task>();
  const [hidden, setHidden] = useState(false);
  // The row to return the focus to, once the list is in sight again.
  const [back, setBack] = useState<string>();
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (back === undefined) return;
    [...(list.current?.querySelectorAll<HTMLElement>("[data-task]") ?? [])]
      .find((row) => row.dataset.task === back)
      ?.focus();
  }, [back]);
  const yours = tasks?.counts.yours ?? 0;
  const unread = notices.data?.unread ?? 0;

  return (
    <div
      data-fill
      className="flex h-[calc(100dvh-var(--spacing-topbar))] min-h-0 md:h-dvh"
    >
      <Tabs
        value={tab}
        onValueChange={setTab}
        className={`w-full shrink-0 gap-0 overflow-y-auto border-r px-2 md:w-105 ${selected ? "hidden md:flex" : ""}`}
        ref={list}
      >
        <InboxHeading title={t("tasks.title")}>
          <TabsList aria-label={t("tasks.tabs")} className={inboxSegments}>
            <TabsTrigger
              value="tasks"
              className={`${inboxSegment} ${inboxSegmentTab}`}
            >
              {t("tasks.tasks")}
              {yours > 0 && <span>{yours}</span>}
            </TabsTrigger>
            <TabsTrigger
              value="notices"
              className={`${inboxSegment} ${inboxSegmentTab}`}
            >
              {t("tasks.notifications")}
              {unread > 0 && <span>{unread}</span>}
            </TabsTrigger>
          </TabsList>
        </InboxHeading>
        <TabsContent value="tasks" className="pb-2">
          <TaskList
            person={person}
            open={tasks}
            failed={!!open.failure}
            asked={asked}
            refresh={open.refresh}
            selected={selected && taskKey(selected)}
            select={(task) => {
              setHidden(narrow());
              setBack(undefined);
              setSelected(task);
            }}
          />
        </TabsContent>
        <TabsContent value="notices" className="pb-4">
          <Notices notices={notices} />
          <InboxRule />
          <div className="px-3">{children}</div>
        </TabsContent>
      </Tabs>
      <section
        aria-label={t("tasks.opened")}
        className={`min-h-0 min-w-0 flex-1 flex-col ${selected ? "flex" : "hidden md:flex"}`}
      >
        {tab !== "tasks" ? null : selected ? (
          <>
            <Button
              variant="ghost"
              size="sm"
              className="m-2 self-start md:hidden touch:h-11"
              onClick={() => {
                setBack(taskKey(selected));
                setSelected(undefined);
              }}
            >
              {t("tasks.back")}
            </Button>
            <TaskPane
              key={taskKey(selected)}
              org={selected.org}
              page={selected.page}
              seen={selected}
              person={person}
              takeFocus={hidden}
            />
          </>
        ) : (
          <p className="px-8 py-9 text-sm text-muted-foreground">
            {t("tasks.choose")}
          </p>
        )}
      </section>
    </div>
  );
}

// The open tasks under the stage each is at, in the order the server
// answers them, and the done ones folded at the end.
function TaskList({
  person,
  open,
  failed,
  asked,
  refresh,
  selected,
  select,
}: {
  person: string;
  open?: Open;
  failed: boolean;
  asked: Set<string>;
  refresh: () => void;
  selected?: string;
  select: (task: Task) => void;
}) {
  const t = useTranslator();
  const [donePages, setDonePages] = useState(0);
  const done = useDone(donePages, asked);
  // One line for an organization, whichever of the two lists lacks it.
  const missed = new Map<string, Missed>(
    [
      ...(open?.missed ?? []),
      ...(donePages > 0 ? (done.data?.missed ?? []) : []),
    ].map((one) => [one.org, one]),
  );

  const row = (task: Task, at: number | undefined, reason?: string) => (
    <li key={taskKey(task)}>
      <TaskRow
        task={task}
        person={person}
        at={at}
        reason={reason}
        current={selected === taskKey(task)}
        select={() => select(task)}
      />
    </li>
  );

  const stages = [...new Set((open?.tasks ?? []).map((one) => one.stage))];
  return (
    <div className="flex min-w-0 flex-col">
      {failed && (
        <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
          {t("tasks.unread")}
        </p>
      )}
      {[...missed.values()].map((one) => (
        <UnreadLine
          key={one.org}
          words={t("tasks.orgUnread", { name: one.name })}
          retry={t("tasks.retry")}
          retryName={t("tasks.retryOrg", { name: one.name })}
          again={() => {
            asked.add(one.org);
            refresh();
            done.refresh();
          }}
        />
      ))}
      {!open && !failed && <RowsLoading />}
      {open?.tasks.length === 0 && (
        <p role="note" className="px-3 py-2 text-sm text-muted-foreground">
          {t("tasks.noTasks")}
        </p>
      )}
      {stages.map((stage, index) => {
        const of = (open?.tasks ?? []).filter((one) => one.stage === stage);
        const word = t(`cowork.task.stage.${stage}`);
        return (
          <section key={stage} className="flex flex-col">
            {index > 0 && <InboxRule />}
            <InboxGroupHeading
              icon={<StageIcon stage={stage} />}
              label={word}
              count={of.length}
              yours={stage === "yours"}
            />
            <ul aria-label={word} className="flex flex-col">
              {of.map((one) => {
                const reason = reasonOf(one);
                return row(
                  one,
                  one.last.id ? one.last.at : undefined,
                  reason && t(reason),
                );
              })}
            </ul>
          </section>
        );
      })}
      {stages.length > 0 && <InboxRule />}
      <button
        type="button"
        aria-expanded={donePages > 0}
        onClick={() => setDonePages(donePages > 0 ? 0 : 1)}
        className={inboxDone}
      >
        <InboxDoneLabel
          label={t("cowork.task.stage.done")}
          action={
            donePages > 0
              ? t("tasks.hideDone")
              : open?.counts.done
                ? t("tasks.showDone", { count: open.counts.done })
                : undefined
          }
        />
      </button>
      {donePages > 0 && (
        <>
          {!!done.failure && (
            <p
              role="status"
              className="px-3 py-2 text-sm text-muted-foreground"
            >
              {t("tasks.unread")}
            </p>
          )}
          {!done.data && !done.failure && <RowsLoading />}
          {done.data?.tasks.length === 0 && (
            <p role="note" className="px-3 py-2 text-sm text-muted-foreground">
              {t("tasks.noDone")}
            </p>
          )}
          <ul
            aria-label={t("cowork.task.stage.done")}
            className="flex flex-col"
          >
            {done.data?.tasks.map((one) => {
              const answer = one.answered?.answer;
              const words =
                answer && ("label" in answer ? answer.label : answer.words);
              return row(one, one.doneAt, words);
            })}
          </ul>
          {done.data?.more && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setDonePages(donePages + 1)}
              className="self-start touch:h-11"
            >
              {t("tasks.more")}
            </Button>
          )}
        </>
      )}
    </div>
  );
}

// Why a row asks for a look, where what the list is told says it.
function reasonOf({ stage, questions, last }: Task) {
  if (stage === "doing") return "tasks.row.working" as const;
  if (stage !== "yours") return undefined;
  if (questions > 0) return "tasks.row.decide" as const;
  if (last.move === "return") return "tasks.row.check" as const;
  if (last.move === "assign") return "tasks.row.new" as const;
  return undefined;
}

function TaskRow({
  task,
  person,
  at,
  reason,
  current,
  select,
}: {
  task: Task;
  person: string;
  at?: number;
  reason?: string;
  current: boolean;
  select: () => void;
}) {
  const t = useTranslator();
  const who = partyOf(task, person);
  // The person's own name is never said to them.
  const self = who.id === person;
  const name = self
    ? t("cowork.task.task.myself")
    : who.name || t("tasks.unknownSender");
  return (
    <button
      type="button"
      data-task={taskKey(task)}
      aria-current={current ? "true" : undefined}
      onClick={select}
      className={inboxRow}
    >
      <InboxRowBody
        avatar={
          who.bot ? (
            <BotAvatar botId={who.id} size={36} className="shrink-0" />
          ) : (
            <InboxInitial name={name} />
          )
        }
        title={task.title || t("tasks.untitled")}
        time={at !== undefined && <When value={new Date(at).toISOString()} />}
        sender={self ? undefined : name}
        organization={task.orgName || task.org}
        reason={reason}
      />
    </button>
  );
}
