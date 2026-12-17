"use client";

import { X } from "lucide-react";
import { useState } from "react";

import type {
  CoworkNode,
  CoworkPerson,
  CoworkSchedule,
  CoworkTodo,
} from "@/features/orgs";
import {
  changeCoworkSchedule,
  changeCoworkTodo,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../../../../_components/action-dialog";

const idle: RegistrationState = { status: "idle" };

const STATUSES = ["planned", "doing", "waiting", "done"] as const;

const control = "h-9 rounded-md border bg-background px-2 text-sm";

const pad = (n: number) => String(n).padStart(2, "0");

/** An instant as a datetime-local input holds it, in this browser's zone. */
function localInput(at: string | undefined) {
  if (!at) return "";
  const d = new Date(at);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** What a datetime-local input holds, as the instant the API takes. */
const instant = (value: string) => (value ? new Date(value).toISOString() : "");

function useName(people: readonly CoworkPerson[]) {
  const t = useTranslator();
  return (id: string) => {
    const one = people.find((p) => p.id === id);
    if (one?.you) return t("cowork.you");
    return one?.name || id;
  };
}

/**
 * Changes a schedule's time, attendees and room whole (ADR-0294). The
 * times are read in the person's own zone and sent as instants.
 */
export function EditSchedule({
  org,
  node,
  schedule,
  people,
  rooms,
}: {
  org: string;
  node: Pick<CoworkNode, "id" | "name" | "version">;
  schedule: CoworkSchedule;
  people: readonly CoworkPerson[];
  rooms: readonly Pick<CoworkNode, "id" | "path">[];
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const name = useName(people);
  const [start, setStart] = useState(() => localInput(schedule.start));
  const [end, setEnd] = useState(() => localInput(schedule.end));
  const [attendees, setAttendees] = useState<string[]>(schedule.attendees);
  const others = people.filter((p) => !attendees.includes(p.id));
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("cowork.editSchedule")}
        </Button>
      }
      title={node.name}
      action={changeCoworkSchedule}
      initialState={idle}
      fields={{ org, id: node.id, version: node.version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3 text-sm">
          <input type="hidden" name="start" value={instant(start)} />
          <input type="hidden" name="end" value={instant(end)} />
          {attendees.map((id) => (
            <input key={id} type="hidden" name="attendee" value={id} />
          ))}
          <label className="flex flex-col gap-1">
            <span>{t("cowork.start")}</span>
            <input
              type="datetime-local"
              required
              value={start}
              onChange={(e) => setStart(e.target.value)}
              className={control}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("cowork.end")}</span>
            <input
              type="datetime-local"
              value={end}
              min={start}
              onChange={(e) => setEnd(e.target.value)}
              className={control}
            />
          </label>
          <fieldset className="flex flex-col gap-1">
            <legend>{t("cowork.column.attendees")}</legend>
            <div className="flex flex-wrap items-center gap-1">
              {attendees.map((id) => (
                <span
                  key={id}
                  className="flex items-center gap-1 rounded-full bg-muted px-2 py-0.5"
                >
                  {name(id)}
                  <button
                    type="button"
                    aria-label={t("cowork.removeAttendee", { name: name(id) })}
                    onClick={() =>
                      setAttendees((was) => was.filter((one) => one !== id))
                    }
                  >
                    <X aria-hidden className="size-3" />
                  </button>
                </span>
              ))}
              {others.length > 0 && (
                <select
                  aria-label={t("cowork.addAttendee")}
                  value=""
                  onChange={(e) => {
                    const id = e.target.value;
                    if (id) setAttendees((was) => [...was, id]);
                  }}
                  className={control}
                >
                  <option value="">{t("cowork.addAttendee")}</option>
                  {others.map((p) => (
                    <option key={p.id} value={p.id}>
                      {name(p.id)}
                    </option>
                  ))}
                </select>
              )}
            </div>
          </fieldset>
          <label className="flex flex-col gap-1">
            <span>{t("cowork.column.room")}</span>
            <select
              name="room"
              defaultValue={schedule.room ?? ""}
              className={control}
            >
              <option value="">{t("cowork.noRoom")}</option>
              {rooms.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.path}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
    </ActionDialog>
  );
}

/**
 * Changes a to-do's assignee, status and due date whole, keeping the
 * bots' runs. Given to a bot, it keeps the person who answered for it
 * accountable; given to a person, they are.
 */
export function EditTodo({
  org,
  node,
  todo,
  people,
}: {
  org: string;
  node: Pick<CoworkNode, "id" | "name" | "version">;
  todo: CoworkTodo;
  people: readonly CoworkPerson[];
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const name = useName(people);
  const [assignee, setAssignee] = useState(todo.assignee ?? "");
  const bot = people.find((p) => p.id === assignee)?.bot ?? false;
  const accountable = assignee && !bot ? assignee : todo.accountable;
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("cowork.editTodo")}
        </Button>
      }
      title={node.name}
      action={changeCoworkTodo}
      initialState={idle}
      fields={{ org, id: node.id, version: node.version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3 text-sm">
          <input type="hidden" name="accountable" value={accountable} />
          <label className="flex flex-col gap-1">
            <span>{t("cowork.column.assignee")}</span>
            <select
              name="assignee"
              value={assignee}
              onChange={(e) => setAssignee(e.target.value)}
              className={control}
            >
              <option value="">{t("cowork.nobody")}</option>
              {people.map((p) => (
                <option key={p.id} value={p.id}>
                  {name(p.id)}
                </option>
              ))}
            </select>
          </label>
          <p className="text-muted-foreground">
            {t("cowork.accountable")}: {name(accountable)}
          </p>
          <label className="flex flex-col gap-1">
            <span>{t("cowork.column.status")}</span>
            <select
              name="status"
              defaultValue={todo.status}
              className={control}
            >
              {STATUSES.map((status) => (
                <option key={status} value={status}>
                  {t(`cowork.status.${status}`)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("cowork.column.due")}</span>
            <input
              type="date"
              name="due"
              defaultValue={todo.due ?? ""}
              className={control}
            />
          </label>
        </div>
      )}
    </ActionDialog>
  );
}

/** Marks a to-do done, keeping everything else it says. */
export function CompleteTodo({
  org,
  node,
  todo,
}: {
  org: string;
  node: Pick<CoworkNode, "id" | "name" | "version">;
  todo: CoworkTodo;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("cowork.complete")}</Button>}
      title={t("cowork.completeAsk", { name: node.name })}
      description={t("cowork.completeSaid")}
      action={changeCoworkTodo}
      initialState={idle}
      fields={{
        org,
        id: node.id,
        version: node.version,
        assignee: todo.assignee ?? "",
        accountable: todo.accountable,
        status: "done",
        due: todo.due ?? "",
      }}
      confirmLabel={t("cowork.complete")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={(state) => state.status === "done"}
    />
  );
}
