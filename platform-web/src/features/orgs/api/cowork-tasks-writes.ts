"use server";

// The writes of tasks and notices (ADR-0377). Each call has a time it
// waits, and one that got no answer is told as such: it may have been
// done all the same.
import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { QuestionShape, TASK_WAIT, TaskShape } from "./cowork-task-model";
import {
  coworkPath,
  pagePath,
  reply,
  send,
  type TaskReply,
} from "./cowork-task-reply";

type Schemas = components["schemas"];

const TaskParser = parserFor<Schemas["CoworkTask"]>()(TaskShape);
const QuestionsParser = parserFor<Schemas["CoworkQuestionList"]>()(
  z.object({ questions: z.array(QuestionShape) }),
);

const Id = z.string().min(1).max(512);
const Ask = z.object({
  text: z.string().max(200),
  buttons: z
    .array(
      z.object({
        label: z.string().max(40),
        kind: z.enum(["primary", "default", "danger"]),
        note: z.string().optional(),
      }),
    )
    .max(8),
});
const Draft = z.object({
  title: z.string().min(1).max(100),
  body: z.string().max(100_000).optional(),
  ask: Ask.optional(),
  assignee: Id.optional(),
  due: z.string().max(64).optional(),
  parent: Id.optional(),
  origin: z.string().max(1024).optional(),
  forOwner: z.boolean().optional(),
});
const Move = z.object({
  move: z.enum([
    "assign",
    "take",
    "progress",
    "wait",
    "ask",
    "return",
    "finish",
    "reopen",
  ]),
  over: z.string().max(512),
  to: Id.optional(),
  note: z.string().max(2000).optional(),
  ask: Ask.optional(),
});
const Answer = z.union([
  z.object({ button: z.number().int().min(0) }),
  z.object({ words: z.string().min(1).max(2000) }),
]);

const signal = () => ({ signal: AbortSignal.timeout(TASK_WAIT) });
const taskAt = (path: string, init: RequestInit) =>
  reply(() =>
    garamFetchAuthenticated(path, TaskParser, { ...init, ...signal() }),
  );

export async function createTask(
  org: string,
  draft: Schemas["CoworkTaskDraft"],
) {
  return taskAt(`${coworkPath(org)}/tasks`, send("POST", Draft.parse(draft)));
}

export async function moveTask(
  org: string,
  page: string,
  draft: Schemas["CoworkTaskMoveDraft"],
) {
  return taskAt(
    `${pagePath(org, page)}/task/moves`,
    send("POST", Move.parse(draft)),
  );
}

const questionPath = (org: string, page: string, question: string) =>
  `${pagePath(org, page)}/questions/${encodeURIComponent(Id.parse(question))}`;

/**
 * Answers a question. One that has its answer or was withdrawn comes
 * back as it stands now, read again, where it can be.
 */
export async function answerQuestion(
  org: string,
  page: string,
  question: string,
  answer: Schemas["CoworkAnswerDraft"],
): Promise<
  TaskReply<z.infer<typeof TaskParser>> & {
    settled?: z.infer<typeof QuestionShape>;
  }
> {
  const answered = await taskAt(
    `${questionPath(org, page, question)}/answer`,
    send("POST", Answer.parse(answer)),
  );
  if (
    answered.ok ||
    (answered.code !== "cowork.answered" &&
      answered.code !== "cowork.question_withdrawn")
  ) {
    return answered;
  }
  const read = await reply(() =>
    garamFetchAuthenticated(
      `${pagePath(org, page)}/questions`,
      QuestionsParser,
      signal(),
    ),
  );
  const settled = read.ok
    ? read.value.questions.find((q) => q.id === question)
    : undefined;
  return settled ? { ...answered, settled } : answered;
}

export async function withdrawQuestion(
  org: string,
  page: string,
  question: string,
) {
  return taskAt(`${questionPath(org, page, question)}/withdraw`, send("POST"));
}

/** Puts a task off for the caller until `until`. */
export async function deferTask(org: string, page: string, until: string) {
  return reply(() =>
    garamFetchAuthenticated(`${pagePath(org, page)}/task/later`, z.unknown(), {
      ...send("PUT", { until: z.iso.datetime().parse(until) }),
      ...signal(),
    }),
  );
}

export async function resumeTask(org: string, page: string) {
  return reply(() =>
    garamFetchAuthenticated(`${pagePath(org, page)}/task/later`, z.unknown(), {
      ...send("DELETE"),
      ...signal(),
    }),
  );
}
