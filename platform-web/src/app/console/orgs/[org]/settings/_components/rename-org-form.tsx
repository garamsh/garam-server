"use client";

import { Check } from "lucide-react";
import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { updateOrg, type UpdateOrgState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

const initialState: UpdateOrgState = { status: "idle" };

/**
 * The organization's name, which is what people see. It is not its
 * identity, so it may change; the identifier may not.
 */
export function RenameOrgForm({ org, name }: { org: string; name: string }) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(updateOrg, initialState);
  const hydrated = useHydrated();
  const [draft, setDraft] = useState(name);
  const empty = draft.trim() === "";
  // Nothing to save until the name differs from the one held.
  const unchanged = draft.trim() === name;

  return (
    <form action={formAction} className="flex max-w-sm flex-col gap-4">
      <input type="hidden" name="org" value={org} />
      <FormField
        label={t("settings.rename.name")}
        error={state.status === "error" ? state.message : undefined}
      >
        {(control) => (
          <Input
            {...control}
            name="name"
            required
            disabled={!hydrated}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
          />
        )}
      </FormField>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="submit"
          disabled={!hydrated || pending || empty || unchanged}
        >
          {pending ? t("settings.saving") : t("settings.save")}
        </Button>
        {state.status === "saved" && (
          <span
            role="status"
            className="flex items-center gap-1 text-muted-foreground"
          >
            <Check aria-hidden className="size-4 text-ok" />
            {t("settings.rename.saved", { name: state.name })}
          </span>
        )}
      </div>
    </form>
  );
}
