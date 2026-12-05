"use client";

import { MoreHorizontal } from "lucide-react";
import { useId, useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  revokeAgentSupervisor,
  type RevokeAgentSupervisorState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";

import { ActionDialog } from "../../../../../_components/action-dialog";

/**
 * The bot's further actions. Stopping it on its PC revokes that PC's
 * supervisor (ADR-0082), after a dialog saying what stops and what
 * stays. `denied` is why the item is inactive, where the server denies
 * `iam:agent.enroll`; it stays in the menu with that reason (ADR-0113).
 */
export function BotMenu({
  org,
  botName,
  supervisor,
  hostName,
  denied,
}: {
  org: string;
  botName: string;
  supervisor: string;
  hostName: string;
  denied: string | null;
}) {
  const hydrated = useHydrated();
  const reasonId = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const [stopping, setStopping] = useState(false);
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
          <DropdownMenuItem
            variant="destructive"
            aria-disabled={denied !== null || undefined}
            aria-describedby={denied !== null ? reasonId : undefined}
            className="flex-col items-start"
            onSelect={(event) => {
              if (denied !== null) event.preventDefault();
              else setStopping(true);
            }}
          >
            <span className={denied !== null ? "opacity-50" : undefined}>
              Stop running on {hostName}…
            </span>
            {denied !== null && (
              <span id={reasonId} className="text-xs text-muted-foreground">
                {denied}
              </span>
            )}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <ActionDialog<RevokeAgentSupervisorState>
        open={stopping}
        onOpenChange={setStopping}
        returnFocus={trigger}
        title={`Stop running ${botName} on ${hostName}?`}
        description={
          <ul className="list-disc space-y-1 pl-5">
            <li>
              garam refuses what {botName} sends from {hostName}, starting right
              away. Programs already started on that PC are not shut down from
              here.
            </li>
            <li>Join requests waiting for {botName} are cancelled.</li>
            <li>The bot, its settings and its memory stay.</li>
            <li>To run it again, use Replace host and let a PC join.</li>
          </ul>
        }
        action={revokeAgentSupervisor}
        initialState={{ status: "idle" }}
        fields={{ org, supervisor }}
        confirmLabel="Stop running"
        pendingLabel="Stopping…"
        destructive
        done={(state) => state.status === "done"}
      />
    </>
  );
}
