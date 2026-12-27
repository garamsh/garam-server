"use client";

import { useActionState } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Label } from "@garam/design/ui/label";
import { createOrg, type CreateOrgState } from "@/features/orgs/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: CreateOrgState = { status: "idle" };

/**
 * Names a new organization and reports back what the action refused.
 * Its button is filled, the one primary action of the screens that
 * hold it; field and button are 40px, 44px under a coarse pointer.
 */
export function CreateOrgForm() {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    refuseUnsent(createOrg),
    initialState,
  );

  return (
    <form
      action={formAction}
      className="flex w-full max-w-[30rem] flex-col gap-3"
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor="name">{t("orgs.new.name")}</Label>
        <Input
          id="name"
          name="name"
          required
          autoFocus
          className="h-10 pointer-coarse:h-11"
        />
      </div>
      {state.status === "error" && <Refusal>{state.message}</Refusal>}
      <div>
        <Button
          type="submit"
          disabled={pending}
          className="h-10 px-4 pointer-coarse:h-11"
        >
          {pending ? t("orgs.new.creating") : t("orgs.new.create")}
        </Button>
      </div>
    </form>
  );
}
