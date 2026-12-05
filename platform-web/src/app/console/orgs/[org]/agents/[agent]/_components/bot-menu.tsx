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
import {
  renameAgent,
  revokeAgentSupervisor,
  type RenameAgentState,
  type RevokeAgentSupervisorState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { AGENT_NAME_MAX_LENGTH } from "@/lib/agent-name";

import { ActionDialog } from "../../../../../_components/action-dialog";
import {
  ApproveHostDialog,
  type Replaces,
} from "../../../../../_components/approve-host-dialog";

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
  const [value, setValue] = useState(name ?? "");
  return (
    <FormField
      label="Name"
      hint="Leave it empty to show the bot by its identifier."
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
 * The bot's actions. Renaming sets the organization's word for it and
 * moves nothing else (ADR-0119). Moving it approves a new PC, and
 * stopping it revokes the PC's supervisor (ADR-0082), after a dialog
 * saying what stops and what stays. An item the server denies, or that
 * cannot apply, stays with its reason.
 */
export function BotMenu({
  org,
  agent,
  botName,
  name,
  renameDenied,
  move,
  stop,
}: {
  org: string;
  agent: string;
  botName: string;
  /** What the organization calls it; null where it calls it nothing. */
  name: string | null;
  renameDenied: string | null;
  move: { replaces: Replaces } | { reason: string };
  /** Set while a PC runs it. */
  stop?: { supervisor: string; hostName: string; denied: string | null };
}) {
  const hydrated = useHydrated();
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState<"rename" | "move" | "stop" | null>(null);
  const toggle = (which: "rename" | "move" | "stop") => (next: boolean) =>
    setOpen(next ? which : null);
  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            type="button"
            variant="outline"
            size="icon"
            aria-label={`More actions for ${botName}`}
            disabled={!hydrated}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto max-w-xs">
          <Item reason={renameDenied} onChoose={() => setOpen("rename")}>
            Rename…
          </Item>
          <Item
            reason={"reason" in move ? move.reason : null}
            onChoose={() => setOpen("move")}
          >
            Move to another PC…
          </Item>
          {stop && (
            <Item
              destructive
              reason={stop.denied}
              onChoose={() => setOpen("stop")}
            >
              Stop running on {stop.hostName}…
            </Item>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <ActionDialog<RenameAgentState>
        open={open === "rename"}
        onOpenChange={toggle("rename")}
        returnFocus={trigger}
        title={`Rename ${botName}`}
        action={renameAgent}
        initialState={{ status: "idle" }}
        fields={{ org, agent }}
        confirmLabel="Save name"
        pendingLabel="Saving…"
        done={(state) => state.status === "saved"}
        outcome={(state) =>
          state.status !== "saved"
            ? null
            : state.name === null
              ? "Name cleared."
              : `Renamed to ${state.name}.`
        }
      >
        {() => <NameField name={name} />}
      </ActionDialog>
      {"replaces" in move && (
        <ApproveHostDialog
          org={org}
          replaces={move.replaces}
          open={open === "move"}
          onOpenChange={toggle("move")}
          returnFocus={trigger}
        />
      )}
      {stop && (
        <ActionDialog<RevokeAgentSupervisorState>
          open={open === "stop"}
          onOpenChange={toggle("stop")}
          returnFocus={trigger}
          title={`Stop running ${botName} on ${stop.hostName}?`}
          description={
            <ul className="list-disc space-y-1 pl-5">
              <li>
                garam stops accepting this bot&apos;s work from {stop.hostName}{" "}
                now. Programs already running on that PC keep running until you
                stop them there.
              </li>
              <li>Join requests waiting for {botName} are cancelled.</li>
              <li>The bot, its settings and its memory stay.</li>
              <li>
                To run it again, use Move to another PC and let a PC join.
              </li>
            </ul>
          }
          action={revokeAgentSupervisor}
          initialState={{ status: "idle" }}
          fields={{ org, supervisor: stop.supervisor }}
          confirmLabel="Stop running"
          pendingLabel="Stopping…"
          destructive
          done={(state) => state.status === "done"}
        />
      )}
    </>
  );
}
