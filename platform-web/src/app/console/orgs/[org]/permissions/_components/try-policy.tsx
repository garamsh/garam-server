"use client";

import { useId, useState, useTransition } from "react";

import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";
import { Input } from "@garam/design/ui/input";

import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  actionGroup,
  CONTEXT_KEYS,
  orderActions,
  THROUGH_A_BOT,
  type Choices,
  type EditorNames,
  type Problem,
} from "./editor/model";
import { actionLabel, keyLabel } from "./editor/words";

export interface TrialQuestion {
  subject: { type: string; grn: string };
  action: string;
  resource: { type: string; grn: string };
  context?: Record<string, string>;
}

type Decision = "allow" | "deny" | "unknown";

/** What one trial answers. */
export type TrialOutcome =
  | {
      status: "ok";
      problems: Problem[];
      /** Context keys the question left out; with any, no decision. */
      needs: string[];
      now?: Decision;
      applied?: Decision;
      /**
       * For a bot a user owns, where acting for that user decides
       * something else than acting on its own, which `now` and
       * `applied` are.
       */
      forOwner?: { now: Decision; applied: Decision };
    }
  /** Past the minute's bound. */
  | { status: "busy" }
  /** Nothing the caller may ask about, there or not. */
  | { status: "nothing" }
  | { status: "failed" };

interface Choice {
  type: string;
  grn: string;
  name: string;
  group: MessageKey;
}

function choices(
  type: string,
  group: MessageKey,
  all: EditorNames["members"],
): Choice[] {
  return all.map(({ grn, name }) => ({ type, group, grn, name }));
}

function Select({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: readonly { value: string; name: string; group?: string }[];
  onChange: (value: string) => void;
}) {
  const id = useId();
  const groups = [...new Set(options.map((option) => option.group))];
  const items = (group?: string) =>
    options
      .filter((option) => option.group === group)
      .map((option) => (
        <option key={option.value} value={option.value}>
          {option.name}
        </option>
      ));
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id}>{label}</label>
      <select
        id={id}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        className="h-9 w-full min-w-0 rounded-md border bg-background px-2"
      >
        {groups.map((group) =>
          group === undefined ? (
            items(group)
          ) : (
            <optgroup key={group} label={group}>
              {items(group)}
            </optgroup>
          ),
        )}
      </select>
    </div>
  );
}

function Answer({ when, decision }: { when: string; decision: Decision }) {
  const t = useTranslator();
  return (
    <div
      role="group"
      aria-label={when}
      className="flex flex-col gap-1 rounded-[10px] border bg-card px-4 py-3"
    >
      <span className="text-muted-foreground">{when}</span>
      <span
        className={`text-lg font-medium ${decision === "deny" ? "text-danger" : ""}`}
      >
        {t(`permissions.try.${decision}`)}
      </span>
    </div>
  );
}

/** Today's answer beside the one with the text in force. */
function Answers({
  replaces,
  now,
  applied,
}: {
  replaces: boolean;
  now: Decision;
  applied: Decision;
}) {
  const t = useTranslator();
  return (
    <div className="grid gap-2 sm:grid-cols-2">
      <Answer when={t("permissions.try.now")} decision={now} />
      <Answer
        when={t(
          replaces
            ? "permissions.try.ifDefault"
            : "permissions.try.ifActivated",
        )}
        decision={applied}
      />
    </div>
  );
}

function Side({ name, children }: { name: string; children: React.ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="flex flex-col gap-1">
      <h3 id={id} className="font-medium">
        {name}
      </h3>
      {children}
    </section>
  );
}

/**
 * One question put to the text as it stands, answered for today and
 * for after the save (ADR-0441). It reads nothing itself: the names and
 * the asking are given to it.
 */
function Trial({
  text,
  names,
  replaces,
  initial,
  ask,
}: {
  initial?: Choices;
  text: string;
  names: EditorNames;
  replaces: boolean;
  ask: (question: TrialQuestion) => Promise<TrialOutcome>;
}) {
  const t = useTranslator();
  const id = useId();
  const [subject, setSubject] = useState("");
  const [action, setAction] = useState("");
  const [resource, setResource] = useState("");
  const [context, setContext] = useState<Record<string, string>>({});
  const [answered, setAnswered] = useState<{
    of: string;
    outcome: TrialOutcome;
  }>();
  const [pending, startTransition] = useTransition();

  const targets: Choice[] = [
    ...choices("Iam::Org", "permissions.editor.kind.Iam::Org", [names.org]),
    ...choices("Iam::Team", "permissions.editor.group.teams", names.teams),
    ...choices(
      "Iam::Project",
      "permissions.editor.group.projects",
      names.projects,
    ),
    ...choices("Iam::Bot", "permissions.editor.group.bots", names.bots),
    ...choices(
      "Iam::Installation",
      "permissions.editor.kind.Iam::Installation",
      names.installations,
    ),
    ...choices(
      "Iam::Operator",
      "permissions.editor.kind.Iam::Operator",
      names.operators,
    ),
  ];
  const offered = new Set(targets.map((one) => one.type));
  const askable = (type: string) =>
    names.catalogue.filter(
      (one) =>
        one.principals.includes(type) &&
        !(type === "Iam::User" && THROUGH_A_BOT.includes(one.name)) &&
        one.resources.some((to) => offered.has(to)),
    );
  const subjects = [
    ...choices("Iam::User", "permissions.editor.group.people", names.members),
    ...choices("Iam::Bot", "permissions.editor.group.bots", names.bots),
  ].filter((one) => askable(one.type).length > 0);

  // The trial starts from what the policy says: who it names, or a
  // kind it names, then what that one may do, and where.
  const named = (initial?.who ?? []).map((target) => target.entity?.grn);
  const kinds = (initial?.who ?? []).map((target) => target.kind);
  const exact = subjects.filter((one) => named.includes(one.grn));
  const matching =
    exact.length > 0
      ? exact
      : subjects.filter((one) => kinds.includes(one.type));
  const wanted = initial?.actions ?? [];
  const first =
    (matching.length > 0 ? matching : subjects).find((one) =>
      askable(one.type).some((may) => wanted.includes(may.name)),
    ) ??
    matching[0] ??
    subjects[0];
  const who = subjects.find((one) => one.grn === subject) ?? first;
  const may = who ? askable(who.type) : [];
  const actions = orderActions(may.map((one) => one.name)).flatMap((name) =>
    may.filter((one) => one.name === name),
  );
  const there = (initial?.where ?? []).map(
    (target) => target.entity?.grn ?? target.within?.grn,
  );
  const offeredByPolicy = actions.filter((one) => wanted.includes(one.name));
  const does =
    actions.find((one) => one.name === action) ??
    offeredByPolicy.find((one) =>
      targets.some(
        (to) => there.includes(to.grn) && one.resources.includes(to.type),
      ),
    ) ??
    offeredByPolicy[0] ??
    actions[0];
  const places = targets.filter((one) => does?.resources.includes(one.type));
  const where =
    places.find((one) => one.grn === resource) ??
    places.find((one) => there.includes(one.grn)) ??
    places[0];
  // A policy may name a subject a trial is not asked of, a connector.
  const unasked = (initial?.who.length ?? 0) > 0 && matching.length === 0;
  if (!who || !does || !where) {
    return <p>{t("permissions.try.noChoice")}</p>;
  }

  const key = (CONTEXT_KEYS as Record<string, string>)[does.name];
  const value = key
    ? (context[key] ??
      initial?.when.find((one) => one.key === key)?.value ??
      "")
    : "";
  const question: TrialQuestion = {
    subject: { type: who.type, grn: who.grn },
    action: does.name,
    resource: { type: where.type, grn: where.grn },
    ...(value.trim() === "" ? {} : { context: { [key]: value } }),
  };
  // An answer is shown only beside the question and text it was to.
  const asked = JSON.stringify([text, question]);
  const outcome = answered?.of === asked ? answered.outcome : undefined;
  const run = () =>
    startTransition(async () => {
      const result = await ask(question).catch((): TrialOutcome => ({
        status: "failed",
      }));
      setAnswered({ of: asked, outcome: result });
    });
  const pick = (all: readonly Choice[]) =>
    all.map((one) => ({
      value: one.grn,
      name: one.name,
      group: t(one.group),
    }));

  return (
    <div className="flex flex-col gap-3">
      {unasked && (
        <p className="text-muted-foreground">
          {t("permissions.try.otherSubject")}
        </p>
      )}
      <Select
        label={t("permissions.try.who")}
        value={who.grn}
        options={pick(subjects)}
        onChange={setSubject}
      />
      <Select
        label={t("permissions.try.action")}
        value={does.name}
        options={actions.map((one) => ({
          value: one.name,
          name: actionLabel(t, one.name),
          group: t(`permissions.editor.actionGroup.${actionGroup(one.name)}`),
        }))}
        onChange={setAction}
      />
      <Select
        label={t("permissions.try.target")}
        value={where.grn}
        options={pick(places)}
        onChange={setResource}
      />
      {does.name.startsWith("iam:document.") && (
        <p className="text-muted-foreground">
          {t("permissions.try.documentNote")}
        </p>
      )}
      {key && (
        <div className="flex flex-col gap-1">
          <label htmlFor={`${id}-context`}>{keyLabel(t, key)}</label>
          <Input
            id={`${id}-context`}
            value={value}
            onChange={(event) =>
              setContext({ ...context, [key]: event.target.value })
            }
            onKeyDown={(event) => {
              if (event.key !== "Enter") return;
              event.preventDefault();
              run();
            }}
          />
        </div>
      )}
      <Button type="button" disabled={pending} onClick={run}>
        {pending ? t("permissions.try.asking") : t("permissions.try.ask")}
      </Button>
      <div aria-live="polite" className="flex flex-col gap-2">
        {outcome &&
          (outcome.status !== "ok" ? (
            <p>{t(`permissions.try.${outcome.status}`)}</p>
          ) : outcome.problems.length > 0 ? (
            <>
              <p>{t("permissions.try.problems")}</p>
              <ul className="text-danger">
                {outcome.problems.map((problem, at) => (
                  <li key={at}>
                    {problem.line !== undefined &&
                      `${t("permissions.editor.place", {
                        line: problem.line,
                        column: problem.column ?? 1,
                      })} `}
                    {problem.message}
                  </li>
                ))}
              </ul>
            </>
          ) : outcome.now && outcome.applied ? (
            <>
              {outcome.forOwner ? (
                <>
                  <Side name={t("permissions.try.onItsOwn")}>
                    <Answers
                      replaces={replaces}
                      now={outcome.now}
                      applied={outcome.applied}
                    />
                  </Side>
                  <Side name={t("permissions.try.forOwner")}>
                    <Answers replaces={replaces} {...outcome.forOwner} />
                  </Side>
                </>
              ) : (
                <Answers
                  replaces={replaces}
                  now={outcome.now}
                  applied={outcome.applied}
                />
              )}
              {[
                outcome.now,
                outcome.applied,
                outcome.forOwner?.now,
                outcome.forOwner?.applied,
              ].includes("unknown") && (
                <p className="text-muted-foreground">
                  {t("permissions.try.unknownNote")}
                </p>
              )}
            </>
          ) : (
            <p>
              {t("permissions.try.needs", {
                keys: outcome.needs.map((one) => keyLabel(t, one)).join(", "),
              })}
            </p>
          ))}
      </div>
    </div>
  );
}

/** The button that opens the trial of a text, and the trial itself. */
export function TryPolicy({
  text,
  ...props
}: {
  kind: "permit" | "guardrail";
  text: string;
  names: EditorNames;
  /** The choices of the text, which the trial starts from. */
  initial?: Choices;
  /** Whether the text takes the place of a stored policy's version. */
  replaces: boolean;
  ask: (question: TrialQuestion) => Promise<TrialOutcome>;
}) {
  const t = useTranslator();
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="font-normal"
          disabled={text.trim() === ""}
        >
          {t("permissions.try.button")}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("permissions.try.title")}</DialogTitle>
          <DialogDescription>{t("permissions.try.note")}</DialogDescription>
        </DialogHeader>
        <Trial
          text={text}
          names={props.names}
          replaces={props.replaces}
          initial={props.initial}
          ask={props.ask}
        />
      </DialogContent>
    </Dialog>
  );
}
