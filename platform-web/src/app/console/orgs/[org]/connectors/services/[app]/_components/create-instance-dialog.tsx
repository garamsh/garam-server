"use client";

import { Plus } from "lucide-react";
import { useActionState, useEffect, useState, type ReactNode } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";
import { Input } from "@garam/design/ui/input";
import { Textarea } from "@garam/design/ui/textarea";
import { cn } from "@garam/design/lib/class-names";
import {
  createInstance,
  type CreateInstanceState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import type { MessageKey } from "@/lib/messages";
import { refuseUnsent } from "@/lib/unsent-action";

import { SettingsButton } from "../../../../../../_components/settings/frame";
import { RegistrationToken } from "../../_components/registration-token";

const initialState: CreateInstanceState = { status: "idle" };

// A call garam's answer never came back from stays in the dialog as a
// refusal rather than closing it as if cancelled (#1631).
const create = refuseUnsent(createInstance, "shared.unsentInstance");

/**
 * Records that the installation has one more instance and shows the
 * token it registers with, once (ADR-0192 decision 1). The kind is a
 * label for the person's own use, whatever they type: garam stores it
 * and never reads it.
 *
 * `label` names the button and the dialog where a page calls the
 * instance something else, as Places calls a connector's instance a
 * cluster; `nameOnly` asks its name alone and leaves the kind and the
 * description unset (ADR-0354). `lead` says at the top of the dialog
 * what is being registered, where the name alone does not. `openedBy`
 * is the query parameter of the address that opens the dialog on
 * arrival; it is then taken out of the address, so a reload does not.
 * `children` stands for the button: the dialog is then drawn around
 * them and a `CreateInstanceTrigger` among them opens it, so the dialog
 * and the token it shows stay where they are while the button moves.
 */
export function CreateInstanceDialog({
  org,
  installation,
  label = "apps.create.trigger",
  lead,
  nameOnly = false,
  openedBy,
  children,
}: {
  org: string;
  installation: string;
  label?: MessageKey;
  lead?: MessageKey;
  nameOnly?: boolean;
  openedBy?: string;
  children?: ReactNode;
}) {
  const [open, setOpen] = useState(openedBy !== undefined);
  const hydrated = useHydrated();
  const t = useTranslator();
  useEffect(() => {
    if (openedBy === undefined) return;
    const address = new URL(window.location.href);
    address.searchParams.delete(openedBy);
    window.history.replaceState(null, "", address);
  }, [openedBy]);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {children ?? (
        <DialogTrigger asChild>
          <Button disabled={!hydrated}>
            <Plus />
            {t(label)}
          </Button>
        </DialogTrigger>
      )}
      <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
        <CreateForm
          org={org}
          installation={installation}
          label={label}
          lead={lead}
          nameOnly={nameOnly}
          onCancel={() => setOpen(false)}
          onDone={() => setOpen(false)}
        />
      </DialogContent>
    </Dialog>
  );
}

/**
 * The button of the dialog drawn around it, as a settings group has its
 * buttons.
 */
export function CreateInstanceTrigger({ label }: { label: MessageKey }) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <DialogTrigger asChild>
      <SettingsButton disabled={!hydrated}>{t(label)}</SettingsButton>
    </DialogTrigger>
  );
}

/**
 * The dialog's form, mounted only while the dialog is open, so a token
 * shown and a refusal both go when it closes.
 */
function CreateForm({
  org,
  installation,
  label,
  lead,
  nameOnly,
  onCancel,
  onDone,
}: {
  org: string;
  installation: string;
  label: MessageKey;
  lead: MessageKey | undefined;
  nameOnly: boolean;
  onCancel: () => void;
  onDone: () => void;
}) {
  const [state, formAction, pending] = useActionState(create, initialState);
  const hydrated = useHydrated();
  const t = useTranslator();

  return (
    <>
      <form action={formAction} className="flex flex-col gap-5">
        <DialogHeader>
          <DialogTitle>{t(label)}</DialogTitle>
          <DialogDescription className={cn(nameOnly && !lead && "sr-only")}>
            {t(lead ?? "apps.create.description")}
          </DialogDescription>
        </DialogHeader>
        <input type="hidden" name="org" value={org} />
        <input type="hidden" name="installation" value={installation} />
        <FormField
          label={t("apps.create.name")}
          hint={nameOnly ? undefined : t("apps.create.nameHint")}
        >
          {(control) => (
            <Input
              {...control}
              name="name"
              required={nameOnly}
              autoFocus={nameOnly}
              autoComplete="off"
              disabled={!hydrated}
            />
          )}
        </FormField>
        {!nameOnly && (
          <>
            <FormField
              label={t("apps.create.kind")}
              hint={t("apps.create.kindHint")}
            >
              {(control) => (
                <Input
                  {...control}
                  name="kind"
                  autoComplete="off"
                  spellCheck={false}
                  disabled={!hydrated}
                />
              )}
            </FormField>
            <FormField
              label={t("apps.create.descriptionLabel")}
              hint={t("apps.create.optional")}
            >
              {(control) => (
                <Textarea
                  {...control}
                  name="description"
                  rows={2}
                  disabled={!hydrated}
                />
              )}
            </FormField>
          </>
        )}
        {state.status === "error" && <Refusal>{state.message}</Refusal>}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onCancel}>
            {t("shared.cancel")}
          </Button>
          <Button type="submit" disabled={!hydrated || pending}>
            {pending ? t("apps.create.pending") : t("apps.create.submit")}
          </Button>
        </DialogFooter>
      </form>
      <RegistrationToken
        name={state.status === "created" ? state.name : ""}
        token={state.status === "created" ? state.registrationToken : null}
        expiresAt={state.status === "created" ? state.expiresAt : undefined}
        connection={state.status === "created" ? state.connection : undefined}
        onDone={onDone}
      />
    </>
  );
}
