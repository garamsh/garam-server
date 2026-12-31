"use client";

import { useActionState } from "react";

import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Label } from "@garam/design/ui/label";
import {
  changePassword,
  type ChangePasswordState,
} from "@/features/auth/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: ChangePasswordState = { status: "idle" };

/** The current password and the new one, for an account that has one. */
export function ChangePasswordForm({ shown }: { shown?: string }) {
  const t = useTranslator();
  const [state, action, pending] = useActionState(
    refuseUnsent(changePassword),
    initialState,
  );
  return (
    <form action={action} className="flex max-w-sm flex-col gap-3">
      <input type="hidden" name="shown" value={shown ?? ""} />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="currentPassword">{t("console.password.current")}</Label>
        <Input
          id="currentPassword"
          name="currentPassword"
          type="password"
          autoComplete="current-password"
          required
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="newPassword">{t("console.password.new")}</Label>
        <Input
          id="newPassword"
          name="newPassword"
          type="password"
          autoComplete="new-password"
          minLength={15}
          maxLength={128}
          aria-describedby="newPasswordHint"
          required
        />
        <p id="newPasswordHint" className="text-sm text-muted-foreground">
          {t("console.password.hint")}
        </p>
      </div>
      {state.status === "refused" && (
        <p role="alert" className="text-sm text-destructive">
          {t(`console.password.${state.why}`)}
        </p>
      )}
      {state.status === "error" && (
        <p role="alert" className="text-sm text-destructive">
          {state.message}
        </p>
      )}
      {state.status === "changed" && (
        <p role="status" className="text-sm">
          {t("console.password.changed")}
        </p>
      )}
      <Button type="submit" className="self-start" disabled={pending}>
        {pending
          ? t("console.password.changing")
          : t("console.password.submit")}
      </Button>
    </form>
  );
}
