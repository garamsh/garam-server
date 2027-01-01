"use client";

import { useActionState } from "react";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";

import {
  startSlackLink,
  type StartSlackLinkState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: StartSlackLinkState = { status: "idle" };

/** The button that opens Slack's sign-in for the person in `shown`. */
export function StartForm({
  org,
  shown,
  again,
}: {
  org: string;
  /** The account the page was drawn for. */
  shown: string;
  /** Whether a try has just failed. */
  again: boolean;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    refuseUnsent(startSlackLink),
    initialState,
  );
  return (
    <form action={formAction} className="flex max-w-md flex-col gap-4">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="shown" value={shown} />
      {state.status === "changed" && (
        <Banner tone="warn" title={t("console.account.changed")} />
      )}
      {state.status === "error" && (
        <Banner tone="danger" title={t("slackLink.failed")}>
          {state.message}
        </Banner>
      )}
      <div>
        <Button type="submit" disabled={pending}>
          {pending
            ? t("slackLink.starting")
            : t(again ? "slackLink.again" : "slackLink.start")}
        </Button>
      </div>
    </form>
  );
}
