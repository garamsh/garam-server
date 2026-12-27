"use client";

import Link from "next/link";
import { useActionState, useState } from "react";

import { Banner } from "@garam/design/components/banner";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  decideDeviceCode,
  type DecideDeviceCodeState,
} from "@/features/auth/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: DecideDeviceCodeState = { status: "idle" };

/**
 * The code a `garam login` printed, and the decision on it (ADR-0120).
 * Approve is the page's one primary action; Deny ends the sign-in. Once
 * garam has the decision the form gives way to what happened, so a
 * code is never decided twice from one page.
 */
export function DeviceForm({ initialCode }: { initialCode: string }) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    refuseUnsent(decideDeviceCode),
    initialState,
  );
  const [code, setCode] = useState(initialCode);

  if (state.status === "approved") {
    return (
      <Banner tone="ok" title={t("device.signedInTitle")}>
        {t("device.signedInBody")}
      </Banner>
    );
  }
  if (state.status === "denied") {
    return (
      <div className="flex flex-col items-start gap-3">
        <Banner tone="info" title={t("device.deniedTitle")}>
          {t("device.deniedBody")}
        </Banner>
        <Button asChild variant="ghost">
          <Link href="/console/orgs">{t("device.goToOrgs")}</Link>
        </Button>
      </div>
    );
  }

  return (
    <form action={formAction} className="flex max-w-sm flex-col gap-4">
      <FormField
        label={t("device.code")}
        error={state.status === "error" ? state.message : undefined}
      >
        {(control) => (
          <Input
            {...control}
            name="userCode"
            value={code}
            onChange={(event) => setCode(event.target.value)}
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            required
            className="font-mono tracking-widest uppercase"
          />
        )}
      </FormField>
      <div className="flex flex-wrap items-center gap-3">
        <Button
          type="submit"
          name="decision"
          value="approve"
          disabled={pending}
        >
          {pending ? t("device.saving") : t("device.approve")}
        </Button>
        <Button
          type="submit"
          name="decision"
          value="deny"
          variant="outline"
          disabled={pending}
        >
          {t("device.deny")}
        </Button>
      </div>
    </form>
  );
}
