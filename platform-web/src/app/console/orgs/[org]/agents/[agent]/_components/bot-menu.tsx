"use client";

import { MoreHorizontal } from "lucide-react";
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
import { useHydrated } from "@/hooks/use-hydrated";
import { AGENT_NAME_MAX_LENGTH } from "@/lib/agent-name";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../_components/action-dialog";
import {
  RunBotsDialog,
  type Run,
} from "../../../../../_components/run-bots-dialog";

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
 * The bot's actions: a cluster's bot is stopped or, once it is stopped,
 * started again (garam#4104), and a bot with a record is renamed, which
 * sets the organization's word for it and moves nothing else
 * (ADR-0119). An item the server denies stays with its reason.
 */
export function BotMenu({
  org,
  agent,
  botName,
  run,
  rename,
}: {
  org: string;
  agent: string;
  botName: string;
  /** What its place may be asked now; left out for a bot on no cluster. */
  run?: { act: Run["act"]; denied: string | null };
  /** Left out for a bot with no record to rename. */
  rename?: {
    /** What the organization calls it; null where it calls it nothing. */
    name: string | null;
    denied: string | null;
  };
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const trigger = useRef<HTMLButtonElement>(null);
  const [renaming, setRenaming] = useState(false);
  const [running, setRunning] = useState<Run | null>(null);
  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            type="button"
            variant="outline"
            size="icon"
            aria-label={t("agentPage.menu.more", { name: botName })}
            disabled={!hydrated}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto max-w-xs">
          {run && (
            <Item
              reason={run.denied}
              onChoose={() =>
                setRunning({
                  act: run.act,
                  bots: [{ id: agent, name: botName }],
                })
              }
            >
              {t(`agentPage.run.${run.act}Item`)}
            </Item>
          )}
          {rename && (
            <Item reason={rename.denied} onChoose={() => setRenaming(true)}>
              {t("agentPage.menu.rename")}
            </Item>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <ActionDialog<RenameAgentState>
        open={renaming}
        onOpenChange={setRenaming}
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
        {() => <NameField name={rename?.name ?? null} />}
      </ActionDialog>
      <RunBotsDialog
        org={org}
        run={running}
        onChange={setRunning}
        returnFocus={trigger}
      />
    </>
  );
}
