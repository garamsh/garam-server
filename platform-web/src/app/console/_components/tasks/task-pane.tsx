"use client";

import { BotAvatar } from "@garam/design/components/bot-avatar";
import {
  InboxDetailHead,
  inboxHeadAction,
  InboxInitial,
  OrgBadge,
} from "@garam/design/components/inbox";
import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import type { Party, Question, Task } from "@garam/design/cowork/port/model.ts";
import {
  codeOf,
  refusalOf,
  type Refusal,
  type TaskPort,
} from "@garam/design/cowork/port/port.ts";
import { QuestionCard } from "@garam/design/cowork/task/question.tsx";
import { TaskFrame } from "@garam/design/cowork/task/task-frame.tsx";
import {
  beginningOf,
  TaskReply,
} from "@garam/design/cowork/task/task-window.tsx";
import { partyOf } from "@garam/design/inbox/party.ts";
import { Button } from "@garam/design/ui/button";
import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  answered,
  createCoworkPort,
  deferTask,
  holdsUnsent,
  resumeTask,
  TASK_CHANGED,
  telling,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { useCoworkEnv } from "../cowork/env";
import { coworkHref } from "../cowork/links";
import { useTaskComments } from "./task-comments";
import { useWebTasks } from "./task-env";
import { usePolled } from "./use-polled";

/** How often the open task is read again. */
export const PANE_MS = 10_000;

// How long "later" puts a task off.
const LATER_MS = 24 * 60 * 60 * 1000;

const NONE: never[] = [];

/**
 * The task of a page as it stands: `shut` where the person may not read
 * it, `plain` where the page is no task any more. Neither is drawn from
 * what was read before; a read that failed otherwise throws.
 */
export async function readTask(
  port: Pick<TaskPort, "getTask">,
  page: string,
): Promise<Task | "shut" | "plain"> {
  try {
    return await port.getTask(page);
  } catch (error) {
    if (codeOf(error) === "cowork.task") return "plain";
    const status =
      typeof error === "object" && error !== null && "status" in error
        ? error.status
        : undefined;
    if (status === 403 || status === 404) return "shut";
    throw error;
  }
}

// The questions of a task to show: the open ones, or else the one that
// was answered last, and every one that ended with words written for it
// and not sent. What was read stays where a read fails.
function useQuestions(
  read: () => Promise<Question[]>,
  task: Task | undefined,
  /** Whether words not sent are held for the question. */
  written: (question: string) => boolean,
) {
  const [kept, setKept] = useState<Question[]>([]);
  const [failed, setFailed] = useState<Refusal>();
  const [answeredOnce, setAnsweredOnce] = useState(false);
  // A read that failed is made again as the person comes back and as a
  // task changes.
  const [turn, setTurn] = useState(0);
  useEffect(() => {
    const again = () => setTurn((was) => was + 1);
    window.addEventListener("focus", again);
    window.addEventListener(TASK_CHANGED, again);
    return () => {
      window.removeEventListener("focus", again);
      window.removeEventListener(TASK_CHANGED, again);
    };
  }, []);
  // What moves a task or its questions.
  const at = task
    ? `${task.last.id} ${task.questions} ${task.answered?.id ?? ""}`
    : undefined;
  useEffect(() => {
    if (at === undefined) return;
    let current = true;
    read().then(
      (all) => {
        if (!current) return;
        setKept(all);
        setAnsweredOnce(true);
        setFailed(undefined);
      },
      (error: unknown) => {
        if (current) setFailed(refusalOf(error));
      },
    );
    return () => {
      current = false;
    };
  }, [read, at, turn]);
  const open = kept.filter((q) => !q.answer && q.withdrawnAt === undefined);
  const last = kept.find((q) => q.id === task?.answered?.id);
  return {
    shown: kept.filter(
      (q) =>
        open.includes(q) ||
        (open.length === 0 && q === last) ||
        ((q.answer || q.withdrawnAt !== undefined) && written(q.id)),
    ),
    failed,
    read: answeredOnce,
  };
}

/**
 * A task beside the list: what it is, what it asks, the moves the
 * server offers the person here and the way to its page. Everything it
 * says is read by it, so what one may no longer read is no longer said,
 * and a read that failed takes nothing away.
 */
export function TaskPane({
  org,
  page,
  seen,
  person,
  takeFocus = false,
}: {
  org: string;
  page: string;
  /** The task as the list had it, until this reads it. */
  seen: Task;
  /** The signed-in person's GRN. */
  person: string;
  /** Whether what opened this is gone from sight, and its focus. */
  takeFocus?: boolean;
}) {
  const t = useTranslator();
  const port = useMemo(() => createCoworkPort(org, { timeZone: "UTC" }), [org]);
  const people = useMemo(
    () => [{ id: person, name: "", bot: false, you: true, owner: false }],
    [person],
  );
  const tasks = useWebTasks(org, person, port);
  const comments = useTaskComments(org, person, port);
  const extra = useMemo(() => ({ ...tasks, comments }), [tasks, comments]);
  const env = useCoworkEnv(people, NONE, undefined, extra);

  const read = useCallback(() => readTask(port, page), [port, page]);
  const found = usePolled(read, PANE_MS);
  const stands = found.data ?? seen;
  const task = typeof stands === "object" ? stands : undefined;
  // What the page begins with, read again as the task moves.
  const [beginning, setBeginning] = useState("");
  const moved = task?.last.id;
  useEffect(() => {
    let current = true;
    port.getPage(page).then(
      (body) => current && setBeginning(beginningOf(body.blocks)),
      // The card says what is asked without it.
      () => {},
    );
    return () => {
      current = false;
    };
  }, [port, page, moved]);
  const [replyAt, setReplyAt] = useState<HTMLDivElement | null>(null);
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (takeFocus) title.current?.focus();
  }, [takeFocus]);
  const questions = useCallback(() => port.listQuestions(page), [port, page]);
  // As the screens name what a person writes in an organization.
  const writer = `${person} ${org}`;
  const written = (id: string) => holdsUnsent(`${writer} answer/${id}`);
  const { shown, failed, read: asked } = useQuestions(questions, task, written);
  // The open questions that wait for this person.
  const waiting = shown.filter(
    (q) => q.yours && !q.answer && q.withdrawnAt === undefined,
  );
  const mine = waiting[0];
  // Whose box stands at the foot: the question that waited as the task
  // was first read, and the comment box once that one is gone, where
  // none did or where a comment was left half written. A box never
  // moves from under its writer, so a question that comes later takes
  // its answer under its own buttons.
  const [foot, setFoot] = useState<string>();
  if (asked && foot !== "comment" && !waiting.some((q) => q.id === foot)) {
    const commenting = holdsUnsent(`${writer} page/${page}`);
    setFoot(foot === undefined && mine && !commenting ? mine.id : "comment");
  }

  const [moving, setMoving] = useState(false);
  const [refused, setRefused] = useState<Refusal>();
  const move = async (work: () => Promise<unknown>) => {
    setMoving(true);
    setRefused(undefined);
    try {
      await work();
    } catch (error) {
      setRefused(refusalOf(error));
    } finally {
      setMoving(false);
    }
  };

  if (!task) {
    return (
      <div className="flex flex-col items-start gap-2 px-8 py-9 max-md:px-4">
        <p role="note" className="text-sm text-muted-foreground">
          {t(stands === "plain" ? "tasks.notTask" : "cowork.task.task.shut")}
        </p>
        {stands === "plain" && (
          <Button asChild variant="outline" size="sm">
            <Link href={coworkHref(org, page)}>{t("tasks.openInCowork")}</Link>
          </Button>
        )}
      </div>
    );
  }
  const problem = refused ?? failed;
  // The server drops it as its time passes.
  const later = task.later !== undefined;
  const organization = task.orgName || task.org;
  // The person's own name is never said to them.
  const nameOf = (party: Party) =>
    party.id === person
      ? t("cowork.task.task.myself")
      : party.name || t("tasks.unknownSender");
  const who = mine?.by ?? partyOf(task, person);
  const name = nameOf(who);
  const replyTo = (party: Party) =>
    t("cowork.task.task.replyTo", { name: nameOf(party) });

  return (
    <CoworkProvider env={env}>
      <article className="flex min-h-0 min-w-0 flex-1 flex-col">
        <InboxDetailHead
          avatar={
            who.bot ? (
              <BotAvatar botId={who.id} size={38} className="shrink-0" />
            ) : (
              <InboxInitial name={name} size="head" />
            )
          }
          name={name}
          affiliation={
            organization !== name && <OrgBadge name={organization} />
          }
        >
          <Button
            asChild
            variant="outline"
            size="sm"
            className={inboxHeadAction}
          >
            <Link href={coworkHref(org, task.page)}>
              {t("tasks.openInCowork")}
            </Link>
          </Button>
          {(["finish", "reopen"] as const)
            .filter((one) => task.moves.includes(one))
            .map((one) => (
              <Button
                key={one}
                variant="outline"
                size="sm"
                className={inboxHeadAction}
                disabled={moving}
                onClick={() =>
                  void move(() =>
                    port.moveTask(task.page, {
                      move: one,
                      over: task.last.id,
                    }),
                  )
                }
              >
                {t(one === "finish" ? "tasks.finish" : "tasks.reopen")}
              </Button>
            ))}
          {(later || task.stage === "yours") && (
            <Button
              variant="outline"
              size="sm"
              className={inboxHeadAction}
              disabled={moving}
              onClick={() =>
                void move(() =>
                  telling(
                    answered(
                      later
                        ? resumeTask(org, task.page)
                        : deferTask(
                            org,
                            task.page,
                            new Date(Date.now() + LATER_MS).toISOString(),
                          ),
                    ),
                  ),
                )
              }
            >
              {t(later ? "tasks.resume" : "tasks.later")}
            </Button>
          )}
        </InboxDetailHead>
        <div className="flex min-h-0 flex-1 flex-col overflow-y-auto px-8 py-9 max-md:px-4">
          {beginning && (
            <p className="mb-6 max-w-159 shrink-0 text-read wrap-anywhere whitespace-pre-line text-foreground/90">
              {beginning}
            </p>
          )}
          <div className="shrink-0 wrap-anywhere">
            <TaskFrame
              stage={task.stage}
              title={task.title || t("tasks.untitled")}
              state={t(`cowork.task.stage.${task.stage}`)}
              headingRef={title}
            >
              {shown.map((question) => (
                <QuestionCard
                  key={question.id}
                  page={task.page}
                  question={question}
                  changed={found.refresh}
                  hug
                  answerIn={
                    question.id === foot
                      ? { place: replyAt, label: replyTo(question.by) }
                      : undefined
                  }
                />
              ))}
            </TaskFrame>
          </div>
          {problem && (
            <p role="alert" className="mt-3 text-xs text-destructive">
              {t(`cowork.task.task.failed.${problem}`)}
            </p>
          )}
        </div>
        <div className="shrink-0 px-8 pb-7 max-md:px-4">
          {foot === "comment" ? (
            <TaskReply
              page={task.page}
              label={
                who.id === person ? t("cowork.comment.reply") : replyTo(who)
              }
              tall
            />
          ) : (
            foot && <div ref={setReplyAt} />
          )}
        </div>
      </article>
    </CoworkProvider>
  );
}
