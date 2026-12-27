"use client";

import { useActionState, useEffect, useRef } from "react";

import {
  changeWorkItem,
  giveWork,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { WorkItem, WorkState } from "@/features/orgs";
import { Time } from "@/components/time";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Label } from "@garam/design/ui/label";
import { cn } from "@garam/design/lib/class-names";

const initialState: RegistrationState = { status: "idle" };

const STATES: readonly WorkState[] = ["working", "waiting", "done"];

/** A work item's state as its mark: the word is always beside it. */
const BADGE: Record<WorkState, string> = {
  working: "bg-warn/15 text-foreground",
  waiting: "bg-muted text-muted-foreground",
  done: "bg-ok/15 text-foreground",
};

/**
 * What a member or bot was given, the open items first, with the way
 * to move an item the caller may move (`movable`, by identifier) and, when the caller may give
 * work, the form that gives it (ADR-0278).
 */
export function WorkItems({
  org,
  assignee,
  items,
  mayGive,
  movable,
}: {
  org: string;
  assignee: string;
  items: readonly WorkItem[];
  mayGive: boolean;
  movable: readonly string[];
}) {
  const t = useTranslator();
  return (
    <section aria-labelledby="working-on" className="flex flex-col gap-3">
      <h2 id="working-on" className="text-base font-semibold">
        {t("people.work.title")}
      </h2>
      {items.length === 0 ? (
        <p className="text-muted-foreground">{t("people.work.empty")}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {items.map((item) => (
            <li
              key={item.id}
              className="flex items-center gap-3 rounded-xl border px-4 py-3"
            >
              <span
                className={cn(
                  "shrink-0 rounded-full px-2 py-0.5 text-xs font-medium",
                  BADGE[item.state],
                )}
              >
                {t(`people.work.state.${item.state}`)}
              </span>
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate font-medium">{item.title}</span>
                {item.context !== undefined && (
                  <span className="truncate text-sm text-muted-foreground">
                    {item.context}
                  </span>
                )}
              </span>
              <span className="shrink-0 text-xs text-muted-foreground">
                <Time value={item.updatedAt} />
              </span>
              {movable.includes(item.id) && <MoveItem org={org} item={item} />}
            </li>
          ))}
        </ul>
      )}
      {mayGive && <GiveWork org={org} assignee={assignee} />}
    </section>
  );
}

function MoveItem({ org, item }: { org: string; item: WorkItem }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [state, action, pending] = useActionState(
    refuseUnsent(changeWorkItem),
    initialState,
  );
  return (
    <form action={action} className="flex shrink-0 items-center gap-1">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="item" value={item.id} />
      {STATES.filter((next) => next !== item.state).map((next) => (
        <Button
          key={next}
          type="submit"
          name="state"
          value={next}
          size="sm"
          variant="outline"
          disabled={!hydrated || pending}
        >
          {t(`people.work.moveTo.${next}`)}
        </Button>
      ))}
      {state.status === "error" && (
        <span role="alert" className="text-sm text-destructive">
          {state.message}
        </span>
      )}
    </form>
  );
}

function GiveWork({ org, assignee }: { org: string; assignee: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const form = useRef<HTMLFormElement>(null);
  const [state, action, pending] = useActionState(
    refuseUnsent(giveWork),
    initialState,
  );
  useEffect(() => {
    if (state.status === "done") form.current?.reset();
  }, [state]);
  return (
    <form
      ref={form}
      action={action}
      aria-label={t("people.work.give")}
      className="flex flex-col gap-3 rounded-xl border p-4"
    >
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="assignee" value={assignee} />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="work-title">{t("people.work.titleLabel")}</Label>
        <Input id="work-title" name="title" required maxLength={200} />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="work-context">{t("people.work.contextLabel")}</Label>
        <Input id="work-context" name="context" maxLength={200} />
      </div>
      <div className="flex items-center gap-3">
        <Button type="submit" size="sm" disabled={!hydrated || pending}>
          {pending ? t("people.work.sending") : t("people.work.submit")}
        </Button>
        {state.status === "error" && (
          <p role="alert" className="text-sm text-destructive">
            {state.message}
          </p>
        )}
      </div>
    </form>
  );
}
