"use client";

import {
  requestBotCreation,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { useHydrated } from "@/hooks/use-hydrated";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** A member the organization may ask, by GRN and the name shown. */
export type AskChoice = { grn: string; label: string };

/**
 * Asks a member to create a bot the organization will own, with the
 * SOUL it wants. The SOUL is read by the member before they answer and
 * cannot be changed after it is sent (ADR-0257).
 */
export function AskBot({
  org,
  members,
  locale,
}: {
  org: string;
  members: AskChoice[];
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("botRequests.ask")}</Button>}
      title={t("botRequests.askTitle")}
      description={<p>{t("botRequests.askBody")}</p>}
      action={requestBotCreation}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("botRequests.askConfirm")}
      dismissLabel={t("botRequests.askDismiss")}
      pendingLabel={t("botRequests.askPending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("botRequests.askMember")}</span>
            <select
              name="user"
              required
              defaultValue=""
              className="h-8 rounded-md border bg-background px-2"
            >
              <option value="" disabled />
              {members.map((member) => (
                <option key={member.grn} value={member.grn}>
                  {member.label}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("botRequests.askName")}</span>
            <Input name="name" required maxLength={100} />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("botRequests.askSoul")}</span>
            <textarea
              name="soul"
              required
              maxLength={65536}
              rows={8}
              className="rounded-md border bg-background px-2 py-1"
            />
          </label>
        </div>
      )}
    </ActionDialog>
  );
}
