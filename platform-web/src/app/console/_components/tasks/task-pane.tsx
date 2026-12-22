"use client";

import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import type { Question, Task } from "@garam/design/cowork/port/model.ts";
import {
  codeOf,
  refusalOf,
  type Refusal,
  type TaskPort,
} from "@garam/design/cowork/port/port.ts";
import { QuestionCard } from "@garam/design/cowork/task/question.tsx";
import { Button } from "@garam/design/ui/button";
import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  answered,
  createCoworkPort,
  deferTask,
  resumeTask,
  TASK_CHANGED,
  telling,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { useCoworkEnv } from "../cowork/env";
import { coworkHref } from "../cowork/links";
import { useTaskComments } from "./task-comments";
import { useWebTasks } from "./task-env";
import { TaskReply } from "./task-reply";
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
// was answered last. What was read stays where a read fails.
function useQuestions(read: () => Promise<Question[]>, task: Task | undefined) {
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
    shown: open.length > 0 ? open : last ? [last] : [],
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
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (takeFocus) title.current?.focus();
  }, [takeFocus]);
  const questions = useCallback(() => port.listQuestions(page), [port, page]);
  const { shown, failed, read: asked } = useQuestions(questions, task);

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
      <div className="flex flex-col items-start gap-2">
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

  return (
    <CoworkProvider env={env}>
      <article className="flex min-w-0 flex-col gap-4">
        <h2
          ref={title}
          tabIndex={-1}
          className="text-lg font-semibold wrap-anywhere"
        >
          {task.title || t("tasks.untitled")}
        </h2>
        <p className="flex flex-wrap gap-x-3 text-xs text-muted-foreground wrap-anywhere">
          <span>{t(`cowork.task.stage.${task.stage}`)}</span>
          <span>{t("tasks.from", { name: task.requestedBy.name })}</span>
          <span>{t("tasks.to", { name: task.assignee.name })}</span>
        </p>
        {shown.map((question) => (
          <div
            key={question.id}
            className="min-w-0 rounded-xl border bg-card p-4 wrap-anywhere"
          >
            <QuestionCard
              page={task.page}
              question={question}
              changed={found.refresh}
            />
          </div>
        ))}
        {/* Another answer to a question is a move, and has its box. */}
        {asked && !shown.some((q) => q.yours && !q.answer) && (
          <TaskReply page={task.page} />
        )}
        {problem && (
          <p role="alert" className="text-xs text-destructive">
            {t(`cowork.task.task.failed.${problem}`)}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button asChild variant="outline" size="sm">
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
              variant="ghost"
              size="sm"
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
        </div>
      </article>
    </CoworkProvider>
  );
}
