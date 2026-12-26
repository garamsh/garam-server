"use client";

import { Check } from "lucide-react";
import Link from "next/link";
import { useActionState, useState } from "react";

import { Banner } from "@garam/design/components/banner";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { declareBot, type DeclareBotState } from "@/features/orgs/actions";
import type { BotPlace, ModelRoute } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ModelHelp } from "../../../../../_components/model-help";
import {
  EngineFields,
  RouteInput,
  useEngine,
} from "../../_components/engine-fields";

const idle: DeclareBotState = { status: "idle" };

const SELECT = "h-8 rounded-md border bg-background px-2";

/**
 * The WorkspaceClass a bot's workspace takes where its cluster reported
 * that one, or none: the class garam-dev and the operator's guide name.
 */
const DEFAULT_CLASS = "standard";

/**
 * Declares a Bot of the organization on one of its places (garam-bot
 * ADR 0097 decision 4). Its engine reaches its model with an API key
 * unless the person picks a subscription, through a model route of the
 * chosen cluster named in `agent.accounts` (garam ADR-0341). Where the cluster
 * reported none for the engine the form says to register one on the
 * cluster first and does not submit; garam refuses the same with
 * `no_model_route`, which reads the same sentence. A route that cannot
 * be used says why, as its cluster said.
 *
 * Every value that is a cluster's own, its namespace, workspace class,
 * model route and model, starts over when another cluster is picked.
 *
 * The bot gets one workspace, `main`, living as long as the bot, of a
 * WorkspaceClass its cluster reported: without one the bot runs no
 * engine. Where the cluster reported several the person picks one,
 * `standard` first where it is among them.
 */
export function DeclareBotForm({
  org,
  places,
  routes,
  defaultEngine,
  classes,
  namespaces,
  unconnected,
  canManage,
}: {
  org: string;
  places: BotPlace[];
  /**
   * The WorkspaceClass names each place's cluster reported, by
   * `<installation>/<instance>`; a place absent or with none takes
   * `standard`.
   */
  classes?: Record<string, string[]>;
  /**
   * The namespaces each place's connector reported, keyed as `classes`;
   * a place absent or with none has its namespace typed.
   */
  namespaces?: Record<string, string[]>;
  /** The places, keyed as `classes`, that never reached garam. */
  unconnected?: string[];
  /**
   * The model routes the organization's clusters reported, or null
   * where they could not be read: nothing is then blocked ahead, the
   * route is typed, and garam's refusal says what is missing.
   */
  routes: ModelRoute[] | null;
  /** The engine garam makes a new bot with, where it said one. */
  defaultEngine?: string;
  /** Whether this person registers clusters, so may add a model. */
  canManage: boolean;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(declareBot, idle);
  const hydrated = useHydrated();
  const [placeKey, setPlaceKey] = useState(() =>
    keyOf(places.find((p) => !unconnected?.includes(keyOf(p))) ?? places[0]),
  );
  const place = places.find((p) => keyOf(p) === placeKey) ?? places[0];
  const reported = classes?.[keyOf(place)] ?? [];
  const classChoices = reported.length > 0 ? reported : [DEFAULT_CLASS];
  const defaultClass = classChoices.includes(DEFAULT_CLASS)
    ? DEFAULT_CLASS
    : classChoices[0];
  const watched = namespaces?.[keyOf(place)] ?? [];
  const placeName = (p: BotPlace) =>
    unconnected?.includes(keyOf(p))
      ? t("orgBots.placeUnconnected", { place: p.name })
      : p.name;
  // A place's routes are those its own cluster reported, so a bot never
  // names another cluster's, or another organization's.
  const engine = useEngine(routes, place.instance, {
    harness: defaultEngine,
  });
  const { harness, known, here, usable, routed, allDown, blocked } = engine;
  const noRoute =
    (routed && known && here.length === 0) || state.status === "noModelRoute";

  return (
    <form action={formAction} className="flex max-w-2xl flex-col gap-4">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="installation" value={place.installation} />
      <input type="hidden" name="instance" value={place.instance} />
      {noRoute && (
        <Banner tone="warn" title={t("orgBots.noModelRoute")}>
          <ModelHelp canManage={canManage} />
        </Banner>
      )}
      {routed && here.length > 0 && usable.length === 0 && (
        <Banner tone="warn" title={t("orgBots.noKeyForEngine", { harness })}>
          <ModelHelp canManage={canManage} />
        </Banner>
      )}
      {allDown && (
        <Banner tone="warn" title={t("orgBots.noUsableModel")}>
          <ModelHelp canManage={canManage} />
        </Banner>
      )}
      <FormField
        label={t("orgBots.name")}
        hint={t("orgBots.nameHint")}
        error={state.status === "invalid" ? t("orgBots.invalid") : undefined}
      >
        {(control) => (
          <Input
            {...control}
            name="name"
            autoComplete="off"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <FormField label={t("orgBots.role")} hint={t("orgBots.roleHint")}>
        {(control) => (
          <Input {...control} name="role" required disabled={!hydrated} />
        )}
      </FormField>
      {places.length > 1 ? (
        <label className="flex flex-col gap-1">
          <span>{t("orgBots.place")}</span>
          <select
            value={placeKey}
            onChange={(event) => setPlaceKey(event.target.value)}
            disabled={!hydrated}
            className={SELECT}
          >
            {places.map((p) => (
              <option key={keyOf(p)} value={keyOf(p)}>
                {placeName(p)}
              </option>
            ))}
          </select>
        </label>
      ) : (
        <p>{t("orgBots.placeOnly", { place: placeName(place) })}</p>
      )}
      {classChoices.length > 1 ? (
        <label className="flex flex-col gap-1">
          <span>{t("orgBots.workspaceClass")}</span>
          <select
            key={placeKey}
            name="workspaceClass"
            defaultValue={defaultClass}
            disabled={!hydrated}
            className={SELECT}
          >
            {classChoices.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
          <span className="text-muted-foreground">
            {t("orgBots.workspaceClassHint")}
          </span>
        </label>
      ) : (
        <input type="hidden" name="workspaceClass" value={defaultClass} />
      )}
      {routed && !known && <RouteInput key={placeKey} />}
      {/* A reported namespace is filled in, so it stays folded. */}
      <details
        key={placeKey}
        open={watched.length === 0 || undefined}
        className="rounded-lg border px-3 py-2 [&[open]]:pb-4"
      >
        <summary className="cursor-pointer rounded-md py-1 text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
          {t("orgBots.changeNamespace")}
        </summary>
        <div className="mt-3 flex flex-col gap-4">
          {watched.length > 1 ? (
            <label className="flex flex-col gap-1">
              <span>{t("orgBots.namespace")}</span>
              <select
                name="namespace"
                defaultValue={watched[0]}
                disabled={!hydrated}
                className={SELECT}
              >
                {watched.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
              <span className="text-muted-foreground">
                {t("orgBots.namespaceHint")}
              </span>
            </label>
          ) : (
            <FormField
              label={t("orgBots.namespace")}
              hint={t("orgBots.namespaceHint")}
            >
              {(control) => (
                <Input
                  {...control}
                  name="namespace"
                  defaultValue={watched[0]}
                  required
                  disabled={!hydrated}
                />
              )}
            </FormField>
          )}
        </div>
      </details>
      {/* The engine and its model keep their defaults unless opened. */}
      <details
        open={(routed && !known) || undefined}
        className="rounded-lg border px-3 py-2 [&[open]]:pb-4"
      >
        <summary className="cursor-pointer rounded-md py-1 text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
          {t("orgBots.engineSection")}
        </summary>
        <div className="mt-3 flex flex-col gap-4">
          <EngineFields engine={engine} />
        </div>
      </details>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={!hydrated || pending || blocked}>
          {pending ? t("orgBots.submitting") : t("orgBots.submit")}
        </Button>
        {state.status === "error" && (
          <span role="alert" className="text-destructive">
            {state.message}
          </span>
        )}
        {state.status === "declared" && (
          <span
            role="status"
            className="flex items-center gap-1 text-muted-foreground"
          >
            <Check aria-hidden className="size-4 text-ok" />
            {t("orgBots.declared", { name: state.name })}
            <Link
              className="underline"
              href={`/console/orgs/${org}/connectors/services/${state.installation}/${state.instance}`}
            >
              {t("orgBots.see")}
            </Link>
          </span>
        )}
      </div>
    </form>
  );
}

function keyOf(place: BotPlace): string {
  return `${place.installation}/${place.instance}`;
}
