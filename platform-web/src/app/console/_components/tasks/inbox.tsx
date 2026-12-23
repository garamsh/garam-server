"use client";

import { InboxRule } from "@garam/design/components/inbox";
import { InboxTabs } from "@garam/design/inbox/heading.tsx";
import { InboxEmpty } from "@garam/design/inbox/notice-list.tsx";
import { OrgFilter } from "@garam/design/inbox/org-filter.tsx";
import { TaskList } from "@garam/design/inbox/task-list.tsx";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import type { Task } from "@garam/design/cowork/port/model.ts";
import { Button } from "@garam/design/ui/button";
import { ExternalLink } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";

import {
  answered,
  listMyDoneTasks,
  listMyTasks,
  taskModel,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "../cowork/links";
import { UnreadLine } from "../unread-line";
import { merged, type Missed, readEveryOrg, without } from "./every-org";
import { InboxContext } from "./inbox-context";
import { kept } from "./inbox-kept";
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

type Kept = {
  tasks?: Open;
  notices?: ReturnType<typeof useNotices>["data"];
};

// Whether a task counts in the person's number, as garam's
// `counts.yours` does: their turn, not put off, and not one they gave
// themselves, have not begun and are asked nothing in.
const counted = (task: Task) =>
  task.stage === "yours" &&
  !task.later &&
  (task.questions > 0 ||
    task.status !== "planned" ||
    task.requestedBy.id !== task.assignee.id);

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
  const [tab, setTab] = useState(initialTab);
  // The organizations asked for again: held rather than state, so that
  // asking starts no read over and the rows there stay.
  const [asked] = useState(() => new Set<string>());
  const [held] = useState(() => kept.get(person) as Kept | undefined);
  // Drawn until the first read has every page.
  const [first, setFirst] = useState<Open>();
  const readTasks = useCallback(() => readOpen(asked, setFirst), [asked]);
  const open = usePolled(readTasks, INBOX_MS);
  const tasks = open.data ?? held?.tasks ?? first;
  const read = useNotices(INBOX_MS, asked);
  const notices = { ...read, data: read.data ?? held?.notices };
  useEffect(() => {
    kept.set(person, { tasks, notices: notices.data });
  }, [person, tasks, notices.data]);
  const [selected, setSelected] = useState<Task>();
  const [hidden, setHidden] = useState(false);
  // The row to return the focus to, once the list is in sight again.
  const [back, setBack] = useState<string>();
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (back === undefined) return;
    [...(list.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [])]
      .find((row) => row.dataset.row === back)
      ?.focus();
  }, [back]);
  const yours = tasks?.counts.yours ?? 0;
  const unread = notices.data?.unread ?? 0;

  // The organizations to narrow to: those of what is listed.
  const named = new Map<string, string>([
    ...(tasks?.tasks ?? []).flatMap((one) =>
      one.org ? [[one.org, one.orgName || one.org] as const] : [],
    ),
    ...(notices.data?.notices ?? []).flatMap((one) =>
      one.org ? [[one.org, one.orgName || one.org] as const] : [],
    ),
  ]);
  const orgs = [...named].map(([id, name]) => ({
    id,
    name,
    yours: (tasks?.tasks ?? []).filter((one) => one.org === id && counted(one))
      .length,
  }));
  const [chosen, setChosen] = useState<string>();
  const only = named.has(chosen ?? "") ? chosen : undefined;

  const [mailless, setMailless] = useState(false);
  // Nothing has come at all: the screen is its heading and one line.
  const empty =
    mailless &&
    !open.failure &&
    !read.failure &&
    !!tasks &&
    tasks.tasks.length === 0 &&
    !tasks.counts.done &&
    tasks.missed.length === 0 &&
    !!notices.data &&
    notices.data.notices.length === 0 &&
    notices.data.missed.length === 0 &&
    !notices.data.outside;

  // A list not yet read has no number: its none is not known.
  const number = (count: number, read: boolean) =>
    read ? String(count) : undefined;

  return (
    <InboxContext.Provider value={{ only, noMail: setMailless }}>
      <div
        data-fill
        className="flex h-[calc(100dvh-var(--spacing-topbar))] min-h-0 md:h-dvh"
      >
        <div
          ref={list}
          className={`flex shrink-0 flex-col overflow-y-auto px-2 ${
            empty ? "w-full" : "w-full border-r md:w-105"
          } ${selected ? "hidden md:flex" : ""}`}
        >
          <div className={empty ? "md:w-101" : undefined}>
            <InboxTabs
              title={t("tasks.title")}
              label={t("tasks.tabs")}
              shown={tab}
              show={setTab}
              tabs={[
                {
                  key: "tasks",
                  label: t("tasks.tasks"),
                  count: number(yours, !!tasks),
                },
                {
                  key: "notices",
                  label: t("tasks.notifications"),
                  count: number(unread, !!notices.data),
                },
              ]}
            />
          </div>
          {empty && <InboxEmpty line={t("tasks.empty")} />}
          {!empty && (
            <div className="flex flex-col gap-2 px-3 pb-1 empty:hidden">
              <OrgFilter
                orgs={orgs}
                total={yours}
                only={only}
                choose={setChosen}
                words={{
                  label: t("tasks.orgFilter"),
                  all: t("tasks.orgAll"),
                  allShort: t("tasks.orgAllShort"),
                }}
              />
            </div>
          )}
          {!empty && tab === "tasks" && (
            <div className="pb-2">
              <Tasks
                person={person}
                open={
                  tasks && only
                    ? {
                        ...tasks,
                        tasks: tasks.tasks.filter((one) => one.org === only),
                      }
                    : tasks
                }
                only={only}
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
            </div>
          )}
          {/* The mail stays drawn, so that it can say it has none. */}
          <div
            hidden={empty || tab !== "notices"}
            className={empty || tab !== "notices" ? "hidden" : "pb-4"}
          >
            {tab === "notices" && <Notices notices={notices} only={only} />}
            <InboxRule />
            <div className="px-3">{children}</div>
          </div>
        </div>
        {!empty && (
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
        )}
      </div>
    </InboxContext.Provider>
  );
}

// The tasks as both apps draw them, and what of each list did not load.
function Tasks({
  person,
  open,
  only,
  failed,
  asked,
  refresh,
  selected,
  select,
}: {
  person: string;
  open?: Open;
  only?: string;
  failed: boolean;
  asked: Set<string>;
  refresh: () => void;
  selected?: string;
  select: (task: Task) => void;
}) {
  const t = useTranslator();
  const router = useRouter();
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
      actions={(task) => [
        {
          key: "cowork",
          label: t("tasks.openInCowork"),
          icon: ExternalLink,
          quick: true,
          run: () => router.push(coworkHref(task.org, task.page)),
        },
      ]}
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
        // Only every organization's done tasks are counted, and not where
        // one of them was not read.
        show:
          only || open?.missed.length
            ? t("tasks.show")
            : open?.counts.done
              ? t("tasks.showDone", { count: open.counts.done })
              : undefined,
        tasks: only
          ? done.data?.tasks.filter((one) => one.org === only)
          : done.data?.tasks,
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
