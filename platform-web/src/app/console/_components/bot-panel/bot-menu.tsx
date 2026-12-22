"use client";

import { MoreHorizontal } from "lucide-react";
import Link from "next/link";
import { useId, useRef, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { Input } from "@garam/design/ui/input";
import { renameAgent, type RenameAgentState } from "@/features/orgs/actions";
import { useCopy } from "@/hooks/use-copy";
import { useHydrated } from "@/hooks/use-hydrated";
import { AGENT_NAME_MAX_LENGTH } from "@/lib/agent-name";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../action-dialog";

/** A menu item that stays, inactive, with its reason (ADR-0113). */
function Item({
  reason,
  destructive = false,
  onChoose,
  children,
}: {
  reason: string | null;
  destructive?: boolean;
  onChoose: () => void;
  children: React.ReactNode;
}) {
  const reasonId = useId();
  return (
    <DropdownMenuItem
      variant={destructive ? "destructive" : "default"}
      aria-disabled={reason !== null || undefined}
      aria-describedby={reason !== null ? reasonId : undefined}
      className="flex-col items-start"
      onSelect={(event) => {
        if (reason !== null) event.preventDefault();
        else onChoose();
      }}
    >
      <span className={reason !== null ? "opacity-50" : undefined}>
        {children}
      </span>
      {reason !== null && (
        <span id={reasonId} className="text-xs text-muted-foreground">
          {reason}
        </span>
      )}
    </DropdownMenuItem>
  );
}

/**
 * The name field, controlled so a refused rename keeps what was typed: a
 * form action resets an uncontrolled field when it completes.
 */
function NameField({ name }: { name: string | null }) {
  const t = useTranslator();
  const [value, setValue] = useState(name ?? "");
  return (
    <FormField
      label={t("agentPage.menu.name")}
      hint={t("agentPage.menu.nameHint")}
    >
      {(control) => (
        <Input
          {...control}
          name="name"
          maxLength={AGENT_NAME_MAX_LENGTH}
          value={value}
          onChange={(event) => setValue(event.target.value)}
        />
      )}
    </FormField>
  );
}

/**
 * The bot's actions beside Chat: its settings screen where there is one,
 * renaming where garam holds its record, and copying its ID, which the
 * console shows nowhere else. Renaming sets the organization's word for
 * it and moves nothing else (ADR-0119). An item the server denies stays
 * with its reason.
 */
export function BotMenu({
  org,
  agent,
  botName,
  settingsHref,
  rename,
}: {
  org: string;
  agent: string;
  botName: string;
  /** The settings screen; null where it holds nothing for this bot. */
  settingsHref: string | null;
  /** Present on a bot garam holds a record of. */
  rename: {
    /** What the organization calls it; null where it calls it nothing. */
    name: string | null;
    denied: string | null;
  } | null;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const { outcome, copy } = useCopy(agent);
  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            type="button"
            variant="outline"
            size="icon-sm"
            className="max-sm:size-11"
            aria-label={t("agentPage.menu.more", { name: botName })}
            disabled={!hydrated}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto max-w-xs">
          {settingsHref && (
            <DropdownMenuItem asChild>
              <Link href={settingsHref}>{t("botProfile.settings")}</Link>
            </DropdownMenuItem>
          )}
          {rename && (
            <Item reason={rename.denied} onChoose={() => setOpen(true)}>
              {t("agentPage.menu.rename")}
            </Item>
          )}
          <DropdownMenuItem onSelect={() => void copy()}>
            {t("botProfile.copyId")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <span role="status" className="sr-only">
        {outcome === "copied"
          ? t("botProfile.idCopied")
          : outcome === "failed"
            ? t("botProfile.idCopyFailed")
            : null}
      </span>
      {rename && (
        <ActionDialog<RenameAgentState>
          open={open}
          onOpenChange={setOpen}
          returnFocus={trigger}
          title={t("agentPage.menu.renameTitle", { name: botName })}
          action={renameAgent}
          initialState={{ status: "idle" }}
          fields={{ org, agent }}
          confirmLabel={t("agentPage.menu.saveName")}
          pendingLabel={t("agentPage.menu.saving")}
          done={(state) => state.status === "saved"}
          outcome={(state) =>
            state.status !== "saved"
              ? null
              : state.name === null
                ? t("agentPage.menu.cleared")
                : t("agentPage.menu.renamed", { name: state.name })
          }
        >
          {() => <NameField name={rename.name} />}
        </ActionDialog>
      )}
    </>
  );
}
