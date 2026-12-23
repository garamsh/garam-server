"use client";

import { MoreHorizontal } from "lucide-react";
import { useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  grantInstallationBotHosting,
  uninstallApp,
  withdrawInstallationBotHosting,
  type InstallationBotHostingState,
  type UninstallAppState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../_components/action-dialog";

const hostingState: InstallationBotHostingState = { status: "idle" };
const uninstallState: UninstallAppState = { status: "idle" };

/**
 * Lets the connector program's clusters host bots, the grant installing
 * it does not carry (ADR-0192 decision 10).
 */
export function AllowBotsDialog({
  org,
  installation,
  label,
  open,
  onOpenChange,
  returnFocus,
  trigger,
}: {
  org: string;
  installation: string;
  label: string;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  returnFocus?: React.RefObject<HTMLElement | null>;
  trigger?: React.ReactElement;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={trigger}
      title={label}
      description={<p>{t("places.program.allowBody")}</p>}
      action={grantInstallationBotHosting}
      initialState={hostingState}
      fields={{ org, installation }}
      confirmLabel={label}
      pendingLabel={t("places.program.allowing")}
      done={(state) => state.status === "granted"}
      open={open}
      onOpenChange={onOpenChange}
      returnFocus={returnFocus}
    />
  );
}

/**
 * The two acts that reach every cluster of the organization at once:
 * withdrawing bot hosting, which revokes the bots' tokens and keeps
 * what was declared so it can be allowed again, and uninstalling the
 * connector program, which nothing undoes (ADR-0192 decision 4).
 */
export function ProgramMenu({
  org,
  orgName,
  installation,
  canHost,
  hosting,
  canRemove,
}: {
  org: string;
  /** What the person types to confirm the removal. */
  orgName: string;
  installation: string;
  /** Whether the caller may change the grant. */
  canHost: boolean;
  /** Whether the installation holds the grant. */
  hosting: boolean;
  canRemove: boolean;
}) {
  const t = useTranslator();
  const [open, setOpen] = useState<"hosting" | "remove" | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const change = (which: "hosting" | "remove") => (next: boolean) =>
    setOpen(next ? which : null);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            type="button"
            variant="ghost"
            size="icon"
            className="max-sm:size-11"
            aria-label={t("places.program.actions")}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto">
          {canHost && (
            <DropdownMenuItem onSelect={() => setOpen("hosting")}>
              {t(hosting ? "places.program.stop" : "places.program.allowAgain")}
            </DropdownMenuItem>
          )}
          {canRemove && (
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setOpen("remove")}
            >
              {t("places.program.remove")}
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {hosting ? (
        <ActionDialog
          title={t("places.program.stop")}
          description={<p>{t("places.program.stopBody")}</p>}
          action={withdrawInstallationBotHosting}
          initialState={hostingState}
          fields={{ org, installation }}
          confirmLabel={t("places.program.stop")}
          pendingLabel={t("places.program.stopping")}
          destructive
          done={(state) => state.status === "withdrawn"}
          open={open === "hosting"}
          onOpenChange={change("hosting")}
          returnFocus={trigger}
        />
      ) : (
        <AllowBotsDialog
          org={org}
          installation={installation}
          label={t("places.program.allowAgain")}
          open={open === "hosting"}
          onOpenChange={change("hosting")}
          returnFocus={trigger}
        />
      )}
      <ActionDialog
        title={t("places.program.remove")}
        description={<p>{t("places.program.removeBody")}</p>}
        action={uninstallApp}
        initialState={uninstallState}
        fields={{ org, installation }}
        confirmLabel={t("places.program.remove")}
        pendingLabel={t("places.program.removing")}
        destructive
        typed={{ phrase: orgName }}
        done={(state) => state.status !== "error"}
        open={open === "remove"}
        onOpenChange={change("remove")}
        returnFocus={trigger}
      />
    </>
  );
}
