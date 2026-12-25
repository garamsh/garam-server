// The wire shapes of tasks (ADR-0377) and what the shared screens read
// them as. The Server Actions parse with the first and the browser maps
// with the second.
import type { Question, Task } from "@garam/design/cowork/port/model.ts";
import type { components } from "@garam/platform-sdk-ts/api";
import { z } from "zod";

type Schemas = components["schemas"];

/** How long a task call waits before it is told as unanswered. */
export const TASK_WAIT = 20_000;

export const Person = z.object({
  id: z.string(),
  name: z.string(),
  bot: z.boolean(),
  // How the bot on an errand is drawn, as it was when it was picked.
  look: z.custom<Schemas["BotLook"]>().optional(),
});
const Time = z.string();

export const QuestionShape = z.object({
  id: z.string(),
  text: z.string(),
  buttons: z.array(z.custom<Schemas["CoworkButton"]>()),
  by: Person,
  at: Time,
  yours: z.boolean(),
  withdrawnAt: Time.optional(),
  answer: z
    .object({
      button: z.number().optional(),
      label: z.string().optional(),
      words: z.string().optional(),
      by: Person,
      at: Time,
    })
    .optional(),
});

export const TaskShape = z.object({
  org: z.string(),
  orgName: z.string(),
  page: z.string(),
  title: z.string(),
  status: z.custom<Schemas["CoworkStatus"]>(),
  stage: z.custom<Schemas["CoworkTaskStage"]>(),
  assignee: Person,
  requestedBy: Person,
  accountable: Person.optional(),
  next: Person.optional(),
  due: z.custom<Schemas["CoworkDateValue"]>().optional(),
  origin: z.string().optional(),
  last: z.object({
    id: z.string(),
    move: z.custom<Schemas["CoworkTaskMove"]["move"]>(),
    by: Person,
    at: Time,
    status: z.custom<Schemas["CoworkStatus"]>(),
    to: Person.optional(),
    note: z.string().optional(),
    question: z.string().optional(),
  }),
  answered: QuestionShape.optional(),
  questions: z.number(),
  moves: z.array(z.custom<Schemas["CoworkTaskMoveKind"]>()),
  later: Time.optional(),
  doneAt: Time.optional(),
});

export type WireTask = z.infer<typeof TaskShape>;
export type WireQuestion = z.infer<typeof QuestionShape>;

const ms = (at: string) => Date.parse(at);

export function questionModel(wire: WireQuestion): Question {
  const { answer } = wire;
  return {
    id: wire.id,
    text: wire.text,
    buttons: wire.buttons,
    by: wire.by,
    at: ms(wire.at),
    yours: wire.yours,
    ...(wire.withdrawnAt && { withdrawnAt: ms(wire.withdrawnAt) }),
    ...(answer && {
      answer: {
        by: answer.by,
        at: ms(answer.at),
        ...(answer.button !== undefined
          ? { button: answer.button, label: answer.label ?? "" }
          : { words: answer.words ?? "" }),
      },
    }),
  };
}

export function taskModel(wire: WireTask): Task {
  const { answered, last, later, doneAt, ...rest } = wire;
  return {
    ...rest,
    last: { ...last, at: last.id ? ms(last.at) : 0 },
    ...(answered && { answered: questionModel(answered) }),
    ...(later && { later: ms(later) }),
    ...(doneAt && { doneAt: ms(doneAt) }),
  } as Task;
}
