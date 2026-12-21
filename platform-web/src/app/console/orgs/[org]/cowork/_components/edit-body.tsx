"use client";

import { useEffect, useId, useState } from "react";

import type { CoworkNode, CoworkPerson } from "@/features/orgs";
import {
  changeCoworkBody,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import {
  ReferenceTextarea,
  type ReferencePage,
} from "@garam/design/components/reference-textarea";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../../../../_components/action-dialog";
import { TYPE_ICON } from "../../../../_components/cowork/types";

const idle: RegistrationState = { status: "idle" };

/** The pages `#` offers: every node of the tree but a drawer and this. */
function pagesOf(nodes: readonly CoworkNode[], except: string) {
  return nodes
    .filter((n) => n.type !== "drawer" && !n.reserved && n.id !== except)
    .map((n): ReferencePage => {
      const Icon = TYPE_ICON[n.type];
      return {
        id: n.id,
        name: n.name,
        where: n.parent,
        icon: <Icon aria-hidden className="size-4 shrink-0" />,
      };
    });
}

/**
 * The body as it is edited, in which `#` links a page and `@` mentions a
 * person or a bot, each written as its markdown reference (ADR-0298).
 */
function BodyField({
  body,
  pages,
  people,
}: {
  body: string;
  pages: ReferencePage[];
  people: readonly CoworkPerson[];
}) {
  const t = useTranslator();
  const [text, setText] = useState(body);
  const id = useId();
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id}>{t("cowork.body")}</label>
      <ReferenceTextarea
        id={id}
        name="body"
        rows={14}
        maxLength={131072}
        value={text}
        onChange={setText}
        pages={pages}
        people={[...people]}
        labels={{
          linkPage: t("cowork.ref.linkPage"),
          mention: t("cowork.ref.mention"),
          bot: t("cowork.ref.bot"),
        }}
        className="w-full rounded-md border bg-transparent px-3 py-2 font-mono text-sm"
      />
      <span className="text-xs text-muted-foreground">
        {t("cowork.ref.hint")}
      </span>
    </div>
  );
}

/**
 * Changes a node's markdown body. What is written goes over the version
 * the dialog was drawn from, so the platform merges it into what others
 * wrote since, and refuses it, saying so, where the same place changed
 * (ADR-0287). `writing` opens it on arrival, as a page just made opens
 * (ADR-0354); the address then drops the `?edit` that asked for it, so
 * reloading the page does not open it again.
 */
export function EditBody({
  org,
  id,
  name,
  version,
  body,
  nodes,
  people,
  writing = false,
}: {
  org: string;
  id: string;
  name: string;
  version: number;
  body: string;
  // The tree, whose pages `#` links, and whom `@` mentions.
  nodes: readonly CoworkNode[];
  people: readonly CoworkPerson[];
  writing?: boolean;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const [open, setOpen] = useState(writing);
  useEffect(() => {
    if (!writing) return;
    const url = new URL(window.location.href);
    url.searchParams.delete("edit");
    window.history.replaceState(null, "", url);
  }, [writing]);
  return (
    <ActionDialog
      open={open}
      onOpenChange={setOpen}
      trigger={<Button disabled={!hydrated}>{t("cowork.edit")}</Button>}
      title={t("cowork.editTitle", { name })}
      action={changeCoworkBody}
      initialState={idle}
      fields={{ org, id, version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <BodyField body={body} pages={pagesOf(nodes, id)} people={people} />
      )}
    </ActionDialog>
  );
}
