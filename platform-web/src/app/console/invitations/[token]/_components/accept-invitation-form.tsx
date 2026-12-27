"use client";

import { useActionState } from "react";
import Link from "next/link";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import {
  acceptInvitation,
  type AcceptInvitationState,
} from "@/features/orgs/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: AcceptInvitationState = { status: "idle" };

/** Carries the token out of the URL and into the accept action. */
export function AcceptInvitationForm({
  token,
  orgName,
}: {
  token: string;
  orgName: string;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    refuseUnsent(acceptInvitation),
    initialState,
  );

  return (
    <form action={formAction} className="flex flex-col items-start gap-3">
      <input type="hidden" name="token" value={token} />
      {state.status === "error" && <Refusal>{state.message}</Refusal>}
      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" disabled={pending}>
          {pending
            ? t("invitation.joining")
            : t("invitation.joinTitle", { org: orgName })}
        </Button>
        <Button asChild variant="ghost">
          <Link href="/console/orgs">{t("invitation.notNow")}</Link>
        </Button>
      </div>
    </form>
  );
}
