"use client";

import { ExternalLink, MoreHorizontal } from "lucide-react";
import { useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  deleteInstance,
  type DeleteInstanceState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../_components/action-dialog";

const initialState: DeleteInstanceState = { status: "idle" };

/** Where the connector program's guide says how it is upgraded. */
export const UPGRADE_GUIDE =
  "https://github.com/garamsh/garam/blob/dev/bot/operator/README.md#upgrading";

/**
 * What a person does with one cluster of the connector program's. garam
 * never dials a cluster (ADR-0012), so upgrading is done on it and the
 * item opens the guide. Disconnecting deletes the organization's record
 * of this instance alone (ADR-0184 decision 7), and the person types its
 * name.
 */
export function ClusterRowMenu({
  org,
  installation,
  instance,
  name,
  version,
  upgradable,
  canDisconnect,
}: {
  org: string;
  installation: string;
  instance: string;
  name: string;
  /** The version the connector last reported, where it did. */
  version: string | undefined;
  /** Whether the row is the connector program's, which the guide upgrades. */
  upgradable: boolean;
  canDisconnect: boolean;
}) {
  const t = useTranslator();
  const [disconnecting, setDisconnecting] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  if (!upgradable && !canDisconnect) return null;
  return (
    <div className="flex justify-end">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            type="button"
            variant="ghost"
            size="icon"
            className="max-sm:size-11"
            aria-label={t("places.row.actions", { name })}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto">
          {upgradable && (
            <DropdownMenuItem asChild>
              <a href={UPGRADE_GUIDE} target="_blank" rel="noreferrer">
                {t("places.row.upgrade")}
                {version !== undefined && (
                  <span className="text-muted-foreground">{version}</span>
                )}
                <ExternalLink aria-hidden />
              </a>
            </DropdownMenuItem>
          )}
          {canDisconnect && (
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setDisconnecting(true)}
            >
              {t("places.row.disconnect")}
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <ActionDialog
        title={t("places.row.disconnectTitle", { name })}
        description={<p>{t("places.row.disconnectBody")}</p>}
        action={deleteInstance}
        initialState={initialState}
        fields={{ org, installation, instance }}
        confirmLabel={t("places.row.disconnect")}
        pendingLabel={t("places.row.disconnecting")}
        destructive
        typed={{ phrase: name }}
        done={(state) => state.status !== "error"}
        open={disconnecting}
        onOpenChange={setDisconnecting}
        returnFocus={trigger}
      />
    </div>
  );
}
