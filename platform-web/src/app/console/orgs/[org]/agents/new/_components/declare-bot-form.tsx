"use client";

import { Check, ChevronRight } from "lucide-react";
import Link from "next/link";
import { useActionState, useState } from "react";

import { Banner } from "@garam/design/components/banner";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { modelLabel } from "@garam/design/lib/models";
import { declareBot, type DeclareBotState } from "@/features/orgs/actions";
import type { BotPlace, ModelRoute } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { ENGINES } from "../../../../../_components/engine-names";
import { ModelHelp } from "../../../../../_components/model-help";
import { orgHref } from "../../../../../_components/navigation";
import {
  EngineFields,
  RouteInput,
  useEngine,
} from "../../_components/engine-fields";

const idle: DeclareBotState = { status: "idle" };

const SELECT = "h-10 w-full rounded-lg border border-input bg-background px-3";

/**
 * Declares a Bot of the organization on one of its places (garam-bot
 * ADR 0097 decision 4). Its engine reaches its model with an API key,
 * through a model route of the
 * chosen cluster named in `agent.accounts` (garam ADR-0341). Where the cluster
 * reported none for the engine the form says to register one on the
 * cluster first and does not submit; garam refuses the same with
 * `no_model_route`, which reads the same sentence. A route that cannot
 * be used says why, as its cluster said.
 *
 * Every value that is a cluster's own, its namespace, model route and
 * model, starts over when another cluster is picked.
 *
 * No size is asked: the cluster's default is taken, and the bot's
 * settings change it.
 */
export function DeclareBotForm({
  org,
  places,
  routes,
  defaultEngine,
  namespaces,
  unconnected,
  canManage,
}: {
  org: string;
  places: BotPlace[];
  /**
   * The namespaces each place's connector reported, by
   * `<installation>/<instance>`; a place absent or with none has its
   * namespace typed.
   */
  namespaces?: Record<string, string[]>;
  /** The places, keyed as `namespaces`, that never reached garam. */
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
  const [state, formAction, pending] = useActionState(
    refuseUnsent(declareBot),
    idle,
  );
  const hydrated = useHydrated();
  const [placeKey, setPlaceKey] = useState(() =>
    keyOf(places.find((p) => !unconnected?.includes(keyOf(p))) ?? places[0]),
  );
  const place = places.find((p) => keyOf(p) === placeKey) ?? places[0];
  const watched = namespaces?.[keyOf(place)] ?? [];
  // A namespace chosen on one cluster says nothing of another's.
  const [chosen, setChosen] = useState<{ place: string; name: string }>();
  const namespace =
    chosen?.place === placeKey ? chosen.name : (watched[0] ?? "");
  const setNamespace = (name: string) => setChosen({ place: placeKey, name });
  const placeName = (p: BotPlace) =>
    unconnected?.includes(keyOf(p))
      ? t("orgBots.placeUnconnected", { place: p.name })
      : p.name;
  // A place's routes are those its own cluster reported, so a bot never
  // names another cluster's, or another organization's.
  const engine = useEngine(routes, place.instance, {
    harness: defaultEngine,
  });
  const { harness, known, here, usable, allDown, blocked } = engine;
  const noRoute =
    (known && here.length === 0) || state.status === "noModelRoute";
  const engineName = ENGINES[harness] ?? harness;
  const engineValue = engine.model
    ? `${engineName}, ${modelLabel(engine.model).name}`
    : t("shell.mybots.engineOwn", { engine: engineName });

  return (
    <form action={formAction} className="flex flex-col gap-5.5">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="installation" value={place.installation} />
      <input type="hidden" name="instance" value={place.instance} />
      {noRoute && (
        <Banner tone="warn" title={t("orgBots.noModelRoute")}>
          <ModelHelp canManage={canManage} />
        </Banner>
      )}
      {here.length > 0 && usable.length === 0 && (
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
            className="h-10"
            autoComplete="off"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <FormField label={t("orgBots.role")} hint={t("orgBots.roleHint")}>
        {(control) => (
          <Input
            {...control}
            name="role"
            className="h-10"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <label className="flex flex-col gap-1.5">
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
      {!known && <RouteInput key={placeKey} />}
      <div className="divide-y rounded-xl border">
        {/* The engine and its model keep their defaults unless opened. */}
        <FoldedRow
          title={t("orgBots.engineSection")}
          value={engineValue}
          open={!known}
        >
          <EngineFields engine={engine} />
        </FoldedRow>
        {/* A reported namespace is filled in, so it stays folded. */}
        <FoldedRow
          key={placeKey}
          title={t("orgBots.namespace")}
          value={namespace}
          open={watched.length === 0}
        >
          {watched.length > 1 ? (
            <label className="flex flex-col gap-1.5">
              <span>{t("orgBots.namespace")}</span>
              <select
                name="namespace"
                value={namespace}
                onChange={(event) => setNamespace(event.target.value)}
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
                  value={namespace}
                  onChange={(event) => setNamespace(event.target.value)}
                  required
                  disabled={!hydrated}
                />
              )}
            </FormField>
          )}
        </FoldedRow>
      </div>
      <div className="mt-1 flex flex-wrap items-center justify-end gap-2">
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
        <Button asChild variant="outline" className="h-9.5 px-4">
          <Link href={orgHref(org, "agents")}>{t("orgBots.cancel")}</Link>
        </Button>
        <Button
          type="submit"
          className="h-9.5 px-4"
          disabled={!hydrated || pending || blocked}
        >
          {pending ? t("orgBots.submitting") : t("orgBots.submit")}
        </Button>
      </div>
    </form>
  );
}

/**
 * A setting that says what it holds while folded. Its fields stay in the
 * form, so what is folded is submitted too.
 */
function FoldedRow({
  title,
  value,
  open,
  children,
}: {
  title: string;
  value: string;
  open: boolean;
  children: React.ReactNode;
}) {
  return (
    <details open={open || undefined} className="group px-4 py-2.5">
      <summary className="flex cursor-pointer list-none items-center gap-3 rounded-md outline-none select-none focus-visible:ring-3 focus-visible:ring-ring/50 [&::-webkit-details-marker]:hidden">
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="font-semibold">{title}</span>
          <span className="truncate text-[0.8125rem] text-muted-foreground">
            {value}
          </span>
        </span>
        <ChevronRight
          aria-hidden
          className="size-4 shrink-0 text-muted-foreground group-open:rotate-90"
        />
      </summary>
      <div className="mt-3 flex flex-col gap-4 pb-2">{children}</div>
    </details>
  );
}

function keyOf(place: BotPlace): string {
  return `${place.installation}/${place.instance}`;
}
