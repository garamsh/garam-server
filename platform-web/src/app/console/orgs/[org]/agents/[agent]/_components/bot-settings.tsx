"use client";

import { Check } from "lucide-react";
import { startTransition, useActionState } from "react";

import { Banner } from "@garam/design/components/banner";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import type {
  BotDeclaration,
  ModelRoute,
  WorkspaceSize,
} from "@/features/orgs";
import { editBot, type EditBotState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  EngineFields,
  RouteInput,
  useEngine,
} from "../../_components/engine-fields";
import { ModelHelp } from "../../../../../_components/model-help";

const idle: EditBotState = { status: "idle" };

/**
 * Changes how a declared bot's engine signs in, which model account it
 * uses, and the size of its computer. Only these are sent: the server action writes them over the
 * declaration as it reads it then, and refuses where its generation is
 * no longer the one shown here. The form submits by hand, so a refused
 * save keeps what was chosen.
 */
export function BotSettings({
  org,
  bot,
  declaration,
  routes,
  canManage,
}: {
  org: string;
  bot: string;
  declaration: BotDeclaration;
  /** The organization's model routes, or null where they could not be read. */
  routes: ModelRoute[] | null;
  /** Whether this person registers clusters, so may add a model. */
  canManage: boolean;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(editBot, idle);
  const hydrated = useHydrated();
  const { installation, instance, generation } = declaration;
  const engine = useEngine(routes, instance, declaration);
  const { harness, known, usable, routed, chosen, allDown, blocked } = engine;
  // The accounts after the first are not edited here, and go back as
  // they were, save those the engine chosen now cannot use: nobody
  // could remove them from this form. Where the routes are unknown, a
  // changed engine drops them all.
  const others = (declaration.accounts ?? []).slice(1);
  const rest = known
    ? others.filter((account) => usable.some((r) => r.name === account))
    : harness === (declaration.harness ?? "claude-code")
      ? others
      : [];

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        const data = new FormData(event.currentTarget);
        startTransition(() => formAction(data));
      }}
      className="flex max-w-3xl flex-col gap-4"
    >
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="bot" value={bot} />
      <input type="hidden" name="installation" value={installation} />
      <input type="hidden" name="instance" value={instance} />
      <input type="hidden" name="generation" value={generation} />
      {routed && known && usable.length === 0 && (
        <Banner tone="warn" title={t("orgBots.noKeyForEngine", { harness })}>
          <ModelHelp canManage={canManage} />
        </Banner>
      )}
      {allDown && (
        <Banner tone="warn" title={t("orgBots.noUsableModel")}>
          <ModelHelp canManage={canManage} />
        </Banner>
      )}
      <EngineFields engine={engine} />
      {routed && !known && (
        <RouteInput defaultValue={declaration.accounts?.[0]} />
      )}
      {routed &&
        rest
          .filter((account) => account !== chosen?.name)
          .map((account) => (
            <input key={account} type="hidden" name="account" value={account} />
          ))}
      {declaration.size && <SizeFields size={declaration.size} />}
      {state.status === "conflict" && (
        <div role="alert" className="flex flex-col items-start gap-2">
          <Banner tone="warn" title={t("orgBots.editConflict")} />
          <Button asChild variant="outline">
            <a href={`/console/orgs/${org}/agents/${bot}?tab=settings`}>
              {t("orgBots.editReload")}
            </a>
          </Button>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={!hydrated || pending || blocked}>
          {pending ? t("orgBots.editSaving") : t("orgBots.editSave")}
        </Button>
        {state.status === "invalid" && (
          <span role="alert" className="text-destructive">
            {t("orgBots.editInvalid")}
          </span>
        )}
        {state.status === "error" && (
          <span role="alert" className="text-destructive">
            {state.message}
          </span>
        )}
        {state.status === "saved" && !pending && (
          <span
            role="status"
            className="flex items-center gap-1 text-muted-foreground"
          >
            <Check aria-hidden className="size-4 text-ok" />
            {t("orgBots.editSaved")}
          </span>
        )}
      </div>
    </form>
  );
}

const SIZE = [
  ["cpu", "orgBots.sizeCpu", "orgBots.sizeCpuHint"],
  ["memory", "orgBots.sizeMemory", "orgBots.sizeMemoryHint"],
  ["disk", "orgBots.sizeDisk", "orgBots.sizeDiskHint"],
] as const;

/** The computer's size, folded: an empty field takes the cluster's own. */
function SizeFields({ size }: { size: WorkspaceSize }) {
  const t = useTranslator();
  return (
    <details className="rounded-lg border px-3 py-2 [&[open]]:pb-4">
      <summary className="cursor-pointer rounded-md py-1 text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
        {t("orgBots.sizeSection")}
      </summary>
      <div className="mt-3 flex flex-col gap-4">
        {SIZE.map(([name, label, hint]) => (
          <FormField key={name} label={t(label)} hint={t(hint)}>
            {(control) => (
              <Input
                {...control}
                name={name}
                defaultValue={size[name]}
                placeholder={t("orgBots.sizeDefault")}
                autoComplete="off"
              />
            )}
          </FormField>
        ))}
      </div>
    </details>
  );
}
