"use client";

import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { SettingsButton } from "@garam/design/settings/frame.tsx";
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
import {
  connectEmailDomain,
  type ConnectEmailDomainState,
} from "@/features/orgs/actions";
import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: ConnectEmailDomainState = { status: "idle" };
const connect: (
  state: ConnectEmailDomainState,
  form: FormData,
) => Promise<ConnectEmailDomainState> = refuseUnsent(connectEmailDomain);

// The refusals this form words itself; any other is said as it came.
function refusalText(
  t: Translate,
  state: ConnectEmailDomainState,
): string | undefined {
  if (state.status !== "error") return undefined;
  const domain = state.name ?? "";
  switch (state.reason) {
    case "email.domain_in_use":
      return t("mailDomains.inUse", { domain });
    case "email.domain_name":
      return t("mailDomains.badName", { domain });
    case "email.domain_limit":
      return t("mailDomains.limit");
    case "email.domain_state":
      return t("mailDomains.already", { domain });
    default:
      return state.message;
  }
}

/**
 * Asks the one thing a connecting needs, the domain. One that receives
 * mail already is refused, and a subdomain of it offered in its place;
 * no way goes past that.
 */
export function ConnectDomainDialog({
  org,
  offered = "",
}: {
  org: string;
  /** What the field holds first. */
  offered?: string;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  // Controlled, so the reset React runs after the action keeps it.
  const [name, setName] = useState(offered);
  const [state, formAction, pending] = useActionState(connect, initialState);
  const taken =
    state.status === "error" && state.reason === "email.domain_in_use"
      ? state.name
      : undefined;
  const subdomain =
    taken === undefined || taken.startsWith("agents.")
      ? undefined
      : `agents.${taken}`;

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <SettingsButton>{t("mailDomains.connect")}</SettingsButton>
      </DialogTrigger>
      <DialogContent>
        <form action={formAction} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{t("mailDomains.connect")}</DialogTitle>
            <DialogDescription>
              {t("mailDomains.connectBody")}
            </DialogDescription>
          </DialogHeader>
          <input type="hidden" name="org" value={org} />
          <FormField
            label={t("mailDomains.field")}
            error={refusalText(t, state)}
          >
            {(control) => (
              <Input
                {...control}
                name="name"
                required
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                inputMode="url"
                placeholder="agents.example.com"
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            )}
          </FormField>
          {subdomain !== undefined && name !== subdomain && (
            <Button
              type="button"
              variant="outline"
              className="self-start"
              onClick={() => setName(subdomain)}
            >
              {t("mailDomains.use", { domain: subdomain })}
            </Button>
          )}
          <DialogFooter>
            <Button type="submit" disabled={pending}>
              {t(pending ? "mailDomains.connecting" : "mailDomains.connect")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
