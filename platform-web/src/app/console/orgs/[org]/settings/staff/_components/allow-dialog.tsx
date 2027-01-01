"use client";

import { useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Textarea } from "@garam/design/ui/textarea";
import {
  allowStaffAccess,
  type StaffGrantWrite,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../_components/action-dialog";
import {
  DAYS,
  OPENS,
  rememberDraft,
  requestOf,
  takeDraft,
  type Draft,
  type Thing,
} from "./draft";
import { TaskSearch } from "./task-search";
import { thingName } from "./words";

type State = { status: "idle" } | StaffGrantWrite;
const initialState: State = { status: "idle" };

/** How long a reason may be, as garam keeps one. */
const MAX_REASON = 500;

/**
 * The window an owner allows garam's staff to read in, or changes what
 * they may: teams and projects, tasks one by one, why, and until when.
 */
export function AllowDialog({
  org,
  me,
  things,
  from,
  close,
  returnFocus,
}: {
  org: string;
  /** Who chooses: what they chose is kept over a sign-in for them alone. */
  me: string;
  /** The teams and projects there are; null where they could not be read. */
  things: readonly Thing[] | null;
  from: Draft;
  close: () => void;
  returnFocus: React.RefObject<HTMLElement | null>;
}) {
  const t = useTranslator();
  const [draft, setDraft] = useState(from);
  const set = (part: Partial<Draft>) => setDraft({ ...draft, ...part });
  const asked = requestOf(draft);
  const changes = draft.changes !== undefined;

  async function allow(state: State): Promise<State> {
    if (asked === null) return state;
    // An older sign-in leaves the page here, and comes back to it.
    rememberDraft(org, me, draft);
    const answer = await allowStaffAccess(org, asked, draft.changes);
    takeDraft(org, me);
    return answer;
  }

  return (
    <ActionDialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
      returnFocus={returnFocus}
      title={t(changes ? "settings.staff.changeTitle" : "settings.staff.allow")}
      description={<p>{t("settings.staff.told")}</p>}
      action={allow}
      initialState={initialState}
      fields={{}}
      blocked={asked === null}
      confirmLabel={t(
        changes ? "settings.staff.change" : "settings.staff.allow",
      )}
      pendingLabel={t(
        changes ? "settings.staff.changing" : "settings.staff.allowing",
      )}
      done={(state) => state.status === "ok"}
    >
      {() => (
        <div className="-mx-1 flex max-h-[60vh] flex-col gap-5 overflow-y-auto px-1">
          <Things
            offered={things}
            chosen={draft.things}
            change={(next) => set({ things: next })}
          />
          <TaskSearch
            org={org}
            tasks={draft.tasks}
            change={(tasks) => set({ tasks })}
          />
          <FormField
            label={t("settings.staff.reason")}
            hint={t("settings.staff.reasonHint")}
          >
            {(control) => (
              <Textarea
                {...control}
                rows={2}
                maxLength={MAX_REASON}
                value={draft.reason}
                onChange={(event) => set({ reason: event.target.value })}
              />
            )}
          </FormField>
          <fieldset className="flex flex-col gap-2 text-sm">
            <legend className="mb-1 font-medium">
              {t("settings.staff.ends")}
            </legend>
            <div className="flex flex-wrap gap-x-5 gap-y-2">
              {DAYS.map((days) => (
                <label key={days} className="flex items-center gap-2">
                  <input
                    type="radio"
                    name="days"
                    className="size-4 accent-foreground"
                    checked={draft.days === days}
                    onChange={() => set({ days })}
                  />
                  {t(`settings.staff.days${days}`)}
                </label>
              ))}
            </div>
          </fieldset>
        </div>
      )}
    </ActionDialog>
  );
}

const same = (a: Thing, b: Thing) => a.kind === b.kind && a.id === b.id;

/** The teams and projects there are, those chosen ticked. */
function Things({
  offered,
  chosen,
  change,
}: {
  offered: readonly Thing[] | null;
  chosen: readonly Thing[];
  change: (things: Thing[]) => void;
}) {
  const t = useTranslator();
  // One that a grant names and the list does not hold any more is still
  // shown, so that it can be taken out.
  const [also] = useState(() =>
    chosen.filter((one) => !offered?.some((other) => same(one, other))),
  );
  const rows = [...(offered ?? []), ...also];
  return (
    <fieldset className="flex flex-col gap-2 text-sm">
      <legend className="mb-1 font-medium">{t("settings.staff.teams")}</legend>
      <p className="text-xs text-muted-foreground">
        {t("settings.staff.teamsLine")}
      </p>
      {offered === null && (
        <p role="alert" className="text-xs text-danger">
          {t("settings.staff.teamsUnread")}
        </p>
      )}
      {offered !== null && rows.length === 0 && (
        <p className="text-muted-foreground">{t("settings.staff.teamsNone")}</p>
      )}
      {rows.length > 0 && (
        <div className="flex max-h-44 flex-col gap-2 overflow-y-auto rounded-lg border p-3">
          {rows.map((row) => (
            <label
              key={`${row.kind}/${row.id}`}
              className="flex items-center gap-2"
            >
              <input
                type="checkbox"
                className="size-4 accent-primary"
                checked={chosen.some((one) => same(one, row))}
                onChange={(event) => {
                  const rest = chosen.filter((one) => !same(one, row));
                  change(
                    event.target.checked
                      ? [...rest, { ...row, opens: OPENS }]
                      : rest,
                  );
                }}
              />
              <span className="min-w-0 truncate">{thingName(row)}</span>
              {row.kind === "project" && (
                <span className="text-xs text-muted-foreground">
                  {t("settings.staff.project")}
                </span>
              )}
            </label>
          ))}
        </div>
      )}
    </fieldset>
  );
}
