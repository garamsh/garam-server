"use client";

import type { Task } from "@garam/design/cowork/port/model.ts";
import { Button } from "@garam/design/ui/button";
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@garam/design/ui/tabs";
import { ChevronDownIcon, ChevronRightIcon } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";

import { LocalTime } from "@/components/local-time";
import {
  answered,
  listMyDoneTasks,
  listMyTasks,
  taskModel,
} from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { Notices, useNotices } from "./notices";
import { TaskPane } from "./task-pane";
import { usePolled } from "./use-polled";

/** How often the lists are read again. */
export const INBOX_MS = 10_000;

// Below this width the list and the open task take each other's place.
const narrow = () => !window.matchMedia("(min-width: 768px)").matches;

const taskKey = (task: Task) => `${task.org}/${task.page}`;

// Every open task, a page after another: what the person's turn is must
// not sit behind a button.
async function readOpen() {
  const tasks: Task[] = [];
  let token: string | undefined;
  let list;
  do {
    list = await answered(listMyTasks(token));
    tasks.push(...list.tasks.map(taskModel));
    token = list.nextPageToken;
  } while (token !== undefined);
  return { tasks, counts: list.counts };
}

/** The done tasks, as many pages of them as were asked for. */
function useDone(pages: number) {
  const read = useCallback(async () => {
    const tasks: Task[] = [];
    let token: string | undefined;
    for (let page = 0; page < pages; page++) {
      const list = await answered(listMyDoneTasks(token));
      tasks.push(...list.tasks.map(taskModel));
      token = list.nextPageToken;
      if (token === undefined) break;
    }
    return { tasks, more: token !== undefined };
  }, [pages]);
  const polled = usePolled(pages > 0 ? read : null, INBOX_MS);
  // The rows there stay while a longer list is on its way.
  const [kept, setKept] = useState(polled.data);
  if (polled.data && polled.data !== kept) setKept(polled.data);
  return { data: polled.data ?? kept, failure: polled.failure };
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
  const open = usePolled(readOpen, INBOX_MS);
  const notices = useNotices(INBOX_MS);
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
  const yours = open.data?.counts.yours ?? 0;
  const unread = notices.data?.unread ?? 0;

  return (
    <Tabs value={tab} onValueChange={setTab}>
      <TabsList aria-label={t("tasks.tabs")}>
        <TabsTrigger value="tasks">
          {t("tasks.tasks")}
          {yours > 0 && <span>{yours}</span>}
        </TabsTrigger>
        <TabsTrigger value="notices">
          {t("tasks.notifications")}
          {unread > 0 && <span>{unread}</span>}
        </TabsTrigger>
      </TabsList>
      <TabsContent value="tasks">
        <div className="grid min-w-0 gap-6 md:grid-cols-2">
          <div
            ref={list}
            className={selected ? "hidden min-w-0 md:block" : "min-w-0"}
          >
            <TaskList
              open={open.data}
              failed={!!open.failure}
              selected={selected && taskKey(selected)}
              select={(task) => {
                setHidden(narrow());
                setBack(undefined);
                setSelected(task);
              }}
            />
          </div>
          <div className={selected ? "min-w-0" : "hidden min-w-0 md:block"}>
            {selected ? (
              <div className="flex flex-col gap-4">
                <Button
                  variant="ghost"
                  size="sm"
                  className="self-start md:hidden"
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
              </div>
            ) : (
              <p className="text-sm text-muted-foreground">
                {t("tasks.choose")}
              </p>
            )}
          </div>
        </div>
      </TabsContent>
      <TabsContent value="notices">
        <div className="flex flex-col gap-6">
          <Notices notices={notices} />
          {children}
        </div>
      </TabsContent>
    </Tabs>
  );
}

// The open tasks under the stage each is at, in the order the server
// answers them, and the done ones folded at the end.
function TaskList({
  open,
  failed,
  selected,
  select,
}: {
  open?: Awaited<ReturnType<typeof readOpen>>;
  failed: boolean;
  selected?: string;
  select: (task: Task) => void;
}) {
  const t = useTranslator();
  const [donePages, setDonePages] = useState(0);
  const done = useDone(donePages);

  const row = (task: Task, at: number | undefined, state: string) => (
    <li key={taskKey(task)}>
      <TaskRow
        task={task}
        at={at}
        state={state}
        current={selected === taskKey(task)}
        select={() => select(task)}
      />
    </li>
  );

  const stages = [...new Set((open?.tasks ?? []).map((one) => one.stage))];
  return (
    <div className="flex min-w-0 flex-col gap-2">
      {failed && (
        <p role="status" className="text-sm text-muted-foreground">
          {t("tasks.unread")}
        </p>
      )}
      {open?.tasks.length === 0 && (
        <p role="note" className="text-sm text-muted-foreground">
          {t("tasks.noTasks")}
        </p>
      )}
      {stages.map((stage) => {
        const of = (open?.tasks ?? []).filter((one) => one.stage === stage);
        const word = t(`cowork.task.stage.${stage}`);
        return (
          <section key={stage}>
            <h2 className="flex gap-2 px-3 py-1 text-xs font-semibold text-muted-foreground">
              <span>{word}</span>
              <span>{of.length}</span>
            </h2>
            <ul aria-label={word} className="flex flex-col">
              {of.map((one) =>
                row(one, one.last.id ? one.last.at : undefined, word),
              )}
            </ul>
          </section>
        );
      })}
      <Button
        variant="ghost"
        size="sm"
        aria-expanded={donePages > 0}
        onClick={() => setDonePages(donePages > 0 ? 0 : 1)}
        className="justify-start text-muted-foreground"
      >
        {donePages > 0 ? (
          <ChevronDownIcon aria-hidden />
        ) : (
          <ChevronRightIcon aria-hidden />
        )}
        {t("cowork.task.stage.done")}
        {!!open?.counts.done && <span>{open.counts.done}</span>}
      </Button>
      {donePages > 0 && (
        <>
          {!!done.failure && (
            <p role="status" className="text-sm text-muted-foreground">
              {t("tasks.unread")}
            </p>
          )}
          {done.data?.tasks.length === 0 && (
            <p role="note" className="text-sm text-muted-foreground">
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
              return row(one, one.doneAt, words || t("cowork.task.stage.done"));
            })}
          </ul>
          {done.data?.more && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setDonePages(donePages + 1)}
              className="self-start"
            >
              {t("tasks.more")}
            </Button>
          )}
        </>
      )}
    </div>
  );
}

function TaskRow({
  task,
  at,
  state,
  current,
  select,
}: {
  task: Task;
  at?: number;
  state: string;
  current: boolean;
  select: () => void;
}) {
  const t = useTranslator();
  const locale = useLocale();
  // Who it waits for, and otherwise who asked for it.
  const who =
    task.stage === "waiting" ? (task.next ?? task.assignee) : task.requestedBy;
  return (
    <button
      type="button"
      data-task={taskKey(task)}
      aria-current={current ? "true" : undefined}
      onClick={select}
      className="flex w-full min-w-0 flex-col gap-1 rounded-md px-3 py-2 text-left outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=true]:bg-accent"
    >
      <span className="max-w-full font-medium wrap-anywhere">
        {task.title || t("tasks.untitled")}
      </span>
      <span className="flex max-w-full flex-wrap gap-x-2 text-xs text-muted-foreground wrap-anywhere">
        <span>{who.name || t("tasks.unknownSender")}</span>
        <span>{task.orgName || task.org}</span>
        <span>{state}</span>
        {at !== undefined && (
          <LocalTime value={new Date(at).toISOString()} locale={locale} />
        )}
      </span>
    </button>
  );
}
