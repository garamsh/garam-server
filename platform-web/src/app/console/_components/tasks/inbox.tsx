"use client";

import {
  InboxHeading,
  InboxRule,
  inboxSegment,
  inboxSegments,
  inboxSegmentTab,
} from "@garam/design/components/inbox";
import { TaskList } from "@garam/design/inbox/task-list.tsx";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import type { Task } from "@garam/design/cowork/port/model.ts";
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
          <Tasks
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

// The tasks as both apps draw them, and what of each list did not load.
function Tasks({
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

  return (
    <TaskList
      t={t}
      keyOf={taskKey}
      viewer={() => person}
      spaceName={(task) => task.orgName || task.org}
      botAvatar={(id) => (
        <BotAvatar botId={id} size={36} className="shrink-0" />
      )}
      when={(at) => <When value={new Date(at).toISOString()} />}
      current={selected}
      select={select}
      tasks={open?.tasks}
      failed={failed}
      notes={
        <>
          {failed && (
            <p
              role="status"
              className="px-3 py-2 text-sm text-muted-foreground"
            >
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
        </>
      }
      loading={<RowsLoading />}
      done={{
        open: donePages > 0,
        toggle: () => setDonePages(donePages > 0 ? 0 : 1),
        show: open?.counts.done
          ? t("tasks.showDone", { count: open.counts.done })
          : undefined,
        tasks: done.data?.tasks,
        failed: !!done.failure && (
          <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
            {t("tasks.unread")}
          </p>
        ),
        more: done.data?.more
          ? {
              label: t("tasks.more"),
              load: () => setDonePages(donePages + 1),
            }
          : undefined,
      }}
    />
  );
}
