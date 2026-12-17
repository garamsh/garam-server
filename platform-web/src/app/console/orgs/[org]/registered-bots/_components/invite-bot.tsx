"use client";

import {
  inviteBotRegistration,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { useHydrated } from "@/hooks/use-hydrated";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** A member the organization may invite, by GRN and the name shown. */
export type InviteChoice = { grn: string; label: string };

/** Invites a member to register a personal bot under a name. */
export function InviteBot({
  org,
  members,
  locale,
}: {
  org: string;
  members: InviteChoice[];
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button disabled={!hydrated}>{t("registeredBots.invite")}</Button>
      }
      title={t("registeredBots.inviteTitle")}
      description={<p>{t("registeredBots.inviteBody")}</p>}
      action={inviteBotRegistration}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("registeredBots.inviteConfirm")}
      dismissLabel={t("registeredBots.inviteDismiss")}
      pendingLabel={t("registeredBots.invitePending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("registeredBots.inviteMember")}</span>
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
            <span>{t("registeredBots.inviteName")}</span>
            <Input name="name" required maxLength={128} />
          </label>
        </div>
      )}
    </ActionDialog>
  );
}
