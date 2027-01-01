"use client";

import { useId, useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Label } from "@garam/design/ui/label";
import {
  readMyTasks,
  readTaskOfLink,
  type ReadableTask,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { orElse } from "@/lib/unsent-action";

import { linkedTask } from "./draft";
import { taskName } from "./words";

/** How many tasks a title finds at once. */
const MOST = 6;

/** What was typed looks like a link, and not like a title. */
const LINK_LIKE = /^(grn:|[a-z]+:\/\/)/i;

/** The tasks opened one by one, found by title or by a pasted link. */
export function TaskSearch({
  org,
  tasks,
  change,
}: {
  org: string;
  tasks: readonly ReadableTask[];
  change: (tasks: ReadableTask[]) => void;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const id = useId();
  const [typed, setTyped] = useState("");
  // Read once, as the person comes to the field. Null: garam gave none.
  const [mine, setMine] = useState<ReadableTask[] | null>();
  const [linked, setLinked] = useState<ReadableTask | null>();
  const asked = useRef(false);
  const latest = useRef<string>(undefined);

  const read = async () => {
    if (asked.current) return;
    asked.current = true;
    const found = await orElse(readMyTasks(org), null);
    asked.current = found !== null;
    setMine(found);
  };
  const type = async (text: string) => {
    setTyped(text);
    setLinked(undefined);
    const link = linkedTask(org, text);
    latest.current = link;
    if (link === undefined) return;
    const found = await orElse(readTaskOfLink(org, link), null);
    if (latest.current === link) setLinked(found);
  };
  const add = (task: ReadableTask) => {
    change([...tasks.filter((one) => one.id !== task.id), task]);
    latest.current = undefined;
    setTyped("");
    setLinked(undefined);
  };

  const text = typed.trim().toLowerCase();
  const isLink = linkedTask(org, typed) !== undefined;
  const source = isLink ? linked && [linked] : mine;
  const offered = (source ?? [])
    .filter((one) => !tasks.some((chosen) => chosen.id === one.id))
    .filter((one) => isLink || one.title?.toLowerCase().includes(text))
    .slice(0, MOST);
  const state = () => {
    if (!isLink && LINK_LIKE.test(text)) return t("settings.staff.otherLink");
    if (source === undefined) return t("settings.staff.finding");
    if (source === null) return t("settings.staff.tasksUnread");
    return offered.length === 0 && !isLink
      ? t("settings.staff.noMatch")
      : undefined;
  };
  const said = text === "" ? undefined : state();

  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t("settings.staff.tasks")}</Label>
      {tasks.length > 0 && (
        <ul
          aria-label={t("settings.staff.tasks")}
          className="flex flex-col gap-1"
        >
          {tasks.map((task) => (
            <li
              key={task.id}
              className="flex items-center justify-between gap-2 text-sm"
            >
              <span className="min-w-0 truncate">{taskName(t, task)}</span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={t("settings.staff.remove", {
                  title: taskName(t, task),
                })}
                onClick={() =>
                  change(tasks.filter((one) => one.id !== task.id))
                }
              >
                {t("settings.staff.takeOut")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <Input
        id={id}
        value={typed}
        disabled={!hydrated}
        autoComplete="off"
        placeholder={t("settings.staff.find")}
        onFocus={() => void read()}
        onChange={(event) => void type(event.target.value)}
        onKeyDown={(event) => {
          // Enter takes the first task found, and does not allow yet.
          if (event.key !== "Enter" || event.ctrlKey || event.metaKey) return;
          event.preventDefault();
          if (event.nativeEvent.isComposing) return;
          if (text !== "" && offered[0]) add(offered[0]);
        }}
      />
      {text !== "" && offered.length > 0 && (
        <ul className="flex flex-col rounded-lg border">
          {offered.map((task) => (
            <li key={task.id}>
              <button
                type="button"
                className="w-full truncate px-3 py-2 text-left text-sm hover:bg-accent focus-visible:bg-accent focus-visible:outline-none"
                aria-label={t("settings.staff.add", {
                  title: taskName(t, task),
                })}
                onClick={() => add(task)}
              >
                {taskName(t, task)}
              </button>
            </li>
          ))}
        </ul>
      )}
      <p role="status" className="text-xs text-muted-foreground empty:hidden">
        {said}
      </p>
    </div>
  );
}
