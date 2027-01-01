"use client";

import { MoreHorizontal } from "lucide-react";
import { useActionState, useRef, useState } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { useCopy } from "@garam/design/hooks/use-copy";
import { SettingsButton } from "@garam/design/settings/frame.tsx";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  checkEmailDomain,
  removeEmailDomain,
  type EmailDomainWriteState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { ActionDialog } from "../../../../../../_components/action-dialog";

const initialState: EmailDomainWriteState = { status: "idle" };
const check: (
  state: EmailDomainWriteState,
  form: FormData,
) => Promise<EmailDomainWriteState> = refuseUnsent(checkEmailDomain);

/**
 * What a person does on a domain's page: copy every record as text,
 * have garam look at them now, and remove the domain.
 */
export function DomainActions({
  org,
  domain,
  name,
  text,
  removal,
}: {
  org: string;
  /** The domain's identifier. */
  domain: string;
  /** Its name as a person reads it. */
  name: string;
  /** Every record, as text to send to who keeps the DNS. */
  text: string;
  /** What removing it costs. */
  removal: React.ReactNode;
}) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(text);
  const [state, formAction, pending] = useActionState(check, initialState);
  const [removing, setRemoving] = useState(false);
  const menu = useRef<HTMLButtonElement>(null);
  const refused =
    outcome === "failed"
      ? t("mailDomains.copyFailed")
      : state.status !== "error"
        ? undefined
        : state.reason === "email.looked_recently"
          ? t("mailDomains.checkedJustNow")
          : state.message;
  return (
    <div className="flex flex-col items-end gap-1 text-sm">
      <div className="flex flex-wrap items-center justify-end gap-2">
        <SettingsButton onClick={copy}>
          {t(
            outcome === "copied" ? "mailDomains.copied" : "mailDomains.copyAll",
          )}
        </SettingsButton>
        <form action={formAction}>
          <input type="hidden" name="org" value={org} />
          <input type="hidden" name="domain" value={domain} />
          <SettingsButton type="submit" disabled={pending}>
            {t(pending ? "mailDomains.checking" : "mailDomains.check")}
          </SettingsButton>
        </form>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              ref={menu}
              type="button"
              variant="ghost"
              size="icon"
              className="max-sm:size-11"
              aria-label={t("mailDomains.actions", { domain: name })}
            >
              <MoreHorizontal aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-auto">
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setRemoving(true)}
            >
              {t("mailDomains.remove")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {refused !== undefined && <Refusal>{refused}</Refusal>}
      <ActionDialog
        title={t("mailDomains.removeTitle", { domain: name })}
        description={removal}
        action={removeEmailDomain}
        initialState={initialState}
        fields={{ org, domain }}
        confirmLabel={t("mailDomains.remove")}
        pendingLabel={t("mailDomains.removing")}
        destructive
        done={(next) => next.status === "done"}
        open={removing}
        onOpenChange={setRemoving}
        returnFocus={menu}
      />
    </div>
  );
}
