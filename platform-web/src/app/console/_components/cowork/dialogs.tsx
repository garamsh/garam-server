"use client";

import { useState } from "react";

import { Input } from "@garam/design/ui/input";
import { cn } from "@garam/design/lib/utils";
import {
  createCoworkNode,
  pinCoworkNode,
  purgeCoworkNode,
  renameCoworkNode,
  restoreCoworkNode,
  trashCoworkNode,
  unpinCoworkNode,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { CoworkNodeType } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../action-dialog";
import {
  MAX_DEPTH,
  NODE_TYPES,
  TYPE_ICON,
  depthOf,
  type TreeNode,
} from "./types";

const idle: RegistrationState = { status: "idle" };
const done = (state: RegistrationState) => state.status === "done";

/**
 * How a dialog opens: from its own `trigger`, or from a menu or a row
 * that holds `open` itself and says where focus goes back.
 */
type Controlled = {
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger?: React.ReactElement;
  returnFocus?: React.RefObject<HTMLElement | null>;
};

/**
 * The `+` of a drawer: a name and the type picker (mockup 14 screen
 * 08), the drawer's default type picked first. A drawer is offered only
 * where one more would stay within three levels.
 */
export function NewNodeDialog({
  org,
  parent,
  parentName,
  defaultType = "page",
  ...controlled
}: Controlled & {
  org: string;
  /** The drawer's path; `""` for the top. */
  parent: string;
  parentName: string;
  defaultType?: CoworkNodeType;
}) {
  const t = useTranslator();
  const depth = depthOf(parent) + 1;
  const [type, setType] = useState<CoworkNodeType>(defaultType);
  return (
    <ActionDialog
      {...controlled}
      title={t("cowork.addTo", { name: parentName })}
      description={
        <p className="text-muted-foreground">
          {t("cowork.newDepth", { depth: String(depth) })}
        </p>
      }
      action={createCoworkNode}
      initialState={idle}
      fields={{ org, parent, type }}
      confirmLabel={t("cowork.make")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
      onOpen={() => setType(defaultType)}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("cowork.name")}</span>
            <Input name="name" required maxLength={100} autoComplete="off" />
          </label>
          <ul
            role="radiogroup"
            aria-label={t("cowork.column.type")}
            className="flex flex-col gap-1"
          >
            {NODE_TYPES.map((candidate) => {
              const Icon = TYPE_ICON[candidate];
              const tooDeep = candidate === "drawer" && depth > MAX_DEPTH;
              return (
                <li key={candidate}>
                  <button
                    type="button"
                    role="radio"
                    aria-checked={type === candidate}
                    disabled={tooDeep}
                    onClick={() => setType(candidate)}
                    className={cn(
                      "flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50",
                      type === candidate && "bg-accent",
                    )}
                  >
                    <span className="flex size-8 items-center justify-center rounded-md bg-muted">
                      <Icon aria-hidden className="size-4" />
                    </span>
                    <span className="flex flex-1 flex-col">
                      <span className="font-medium">
                        {t(`cowork.type.${candidate}`)}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {t(`cowork.hint.${candidate}`)}
                      </span>
                    </span>
                    {candidate === defaultType && (
                      <span className="rounded-full border px-2 py-0.5 text-xs text-primary">
                        {t("cowork.drawerDefault")}
                      </span>
                    )}
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </ActionDialog>
  );
}

/** Renames a node where it is. */
export function RenameDialog({
  org,
  node,
  ...controlled
}: Controlled & { org: string; node: TreeNode }) {
  const t = useTranslator();
  return (
    <ActionDialog
      {...controlled}
      title={t("cowork.rename")}
      action={renameCoworkNode}
      initialState={idle}
      fields={{ org, id: node.id, parent: node.parent }}
      confirmLabel={t("cowork.rename")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("cowork.name")}</span>
          <Input
            name="name"
            required
            maxLength={100}
            defaultValue={node.name}
            autoComplete="off"
          />
        </label>
      )}
    </ActionDialog>
  );
}

/** Moves a node, with what it holds, to the trash. */
export function TrashDialog({
  org,
  node,
  ...controlled
}: Controlled & { org: string; node: TreeNode }) {
  const t = useTranslator();
  return (
    <ActionDialog
      {...controlled}
      title={t("cowork.toTrash")}
      description={<p>{t("cowork.toTrashSaid", { name: node.name })}</p>}
      action={trashCoworkNode}
      initialState={idle}
      fields={{ org, id: node.id }}
      confirmLabel={t("cowork.toTrash")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      destructive
      done={done}
    />
  );
}

/** Pins a node for the organization, or takes its pin off (ADR-0288). */
export function PinDialog({
  org,
  node,
  pinned,
  ...controlled
}: Controlled & { org: string; node: TreeNode; pinned: boolean }) {
  const t = useTranslator();
  const label = pinned ? t("cowork.unpin") : t("cowork.pin");
  return (
    <ActionDialog
      {...controlled}
      title={label}
      description={
        <p>
          {pinned
            ? t("cowork.unpinSaid", { name: node.name })
            : t("cowork.pinSaid", { name: node.name })}
        </p>
      }
      action={pinned ? unpinCoworkNode : pinCoworkNode}
      initialState={idle}
      fields={{ org, id: node.id }}
      confirmLabel={label}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    />
  );
}

/** Puts a node in the trash back in the drawer it came from. */
export function RestoreDialog({
  org,
  id,
  name,
  from,
  trigger,
}: {
  org: string;
  id: string;
  name: string;
  /** The drawer it came from, as words. */
  from: string;
  trigger: React.ReactElement;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={trigger}
      title={t("cowork.restore")}
      description={<p>{t("cowork.restoreSaid", { name, path: from })}</p>}
      action={restoreCoworkNode}
      initialState={idle}
      fields={{ org, id }}
      confirmLabel={t("cowork.restore")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    />
  );
}

/** Deletes a node in the trash, with what it holds, for good. */
export function PurgeDialog({
  org,
  id,
  name,
  trigger,
}: {
  org: string;
  id: string;
  name: string;
  trigger: React.ReactElement;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={trigger}
      title={t("cowork.purge")}
      description={<p>{t("cowork.purgeSaid", { name })}</p>}
      action={purgeCoworkNode}
      initialState={idle}
      fields={{ org, id }}
      confirmLabel={t("cowork.purge")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      destructive
      done={done}
    />
  );
}
