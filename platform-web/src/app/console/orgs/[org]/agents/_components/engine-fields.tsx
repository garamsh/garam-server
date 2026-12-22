"use client";

import { useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import {
  ModelPicker,
  type ModelPickerWords,
} from "@garam/design/components/model-picker";
import { engineModels, preferredModel } from "@garam/design/lib/models";
import { Input } from "@garam/design/ui/input";
import type { ModelRoute } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { routeTrouble } from "@/lib/model-route-state";

import { HARNESSES, routesOn, usableRoutes } from "./harness-routes";

const SELECT = "h-8 rounded-md border bg-background px-2";

type Auth = "apiKey" | "subscription";

/** What a bot already declares of its engine; a new bot has none of it. */
export type EngineDeclared = {
  harness?: string;
  auth?: Auth;
  model?: string;
  accounts?: string[];
};

/**
 * What a person has chosen for a bot's engine, over the model routes
 * the cluster of `instance` reported. `routes` is null where they could
 * not be read.
 */
export function useEngine(
  routes: ModelRoute[] | null,
  instance: string,
  declared: EngineDeclared = {},
) {
  const [harness, setHarness] = useState(declared.harness ?? HARNESSES[0].id);
  const [auth, setAuth] = useState<Auth>(declared.auth ?? "apiKey");
  // A route picked on one cluster says nothing of another's.
  const [picked, setPicked] = useState({
    instance,
    route: declared.accounts?.[0] ?? "",
  });
  const route = picked.instance === instance ? picked.route : "";
  const here = routesOn(routes ?? [], instance);
  const usable = usableRoutes(routes ?? [], instance, harness);
  const chosen = usable.find((r) => r.name === route) ?? usable[0];
  const known = routes !== null;
  const routed = auth === "apiKey";

  // Models follow the route with a key, and the engine without one.
  const listed = routed ? (chosen?.allowedModels ?? []) : engineModels(harness);
  const models =
    routed || listed.length === 0 || !declared.model
      ? listed
      : [...new Set([...listed, declared.model])];
  const down = routed && chosen?.ready.status === "False";
  // A model picked for one list says nothing of another's.
  const list = `${instance}/${harness}/${auth}/${routed ? chosen?.name : ""}`;
  const [pickedModel, setPickedModel] = useState<{
    list: string;
    model: string;
  }>();
  const kept =
    declared.model && (!routed || models.includes(declared.model))
      ? declared.model
      : undefined;
  const model =
    pickedModel?.list === list
      ? pickedModel.model
      : (kept ?? (routed && !down ? preferredModel(models) : ""));

  return {
    harness,
    setHarness,
    auth,
    setAuth,
    setRoute: (name: string) => setPicked({ instance, route: name }),
    setModel: (next: string) => setPickedModel({ list, model: next }),
    instance,
    declared,
    known,
    here,
    usable,
    routed,
    chosen,
    models,
    model,
    down,
    /** The engine has routes and not one of them works. */
    allDown:
      routed &&
      usable.length > 0 &&
      usable.every((r) => r.ready.status === "False"),
    /** No model can be named, so garam would refuse the bot. */
    blocked: routed && known && model === "",
  };
}

/** The route typed by name, where the clusters' routes could not be read. */
export function RouteInput({ defaultValue }: { defaultValue?: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <FormField label={t("orgBots.route")} hint={t("orgBots.routeHint")}>
      {(control) => (
        <Input
          {...control}
          name="account"
          autoComplete="off"
          defaultValue={defaultValue}
          required
          disabled={!hydrated}
        />
      )}
    </FormField>
  );
}

/**
 * The engine, how it signs in, its model route and its model, sent as
 * `harness`, `auth`, `account` and `model`.
 */
export function EngineFields({
  engine,
}: {
  engine: ReturnType<typeof useEngine>;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const { harness, auth, declared, routed, usable, chosen } = engine;
  const { instance, models, model, down } = engine;
  const trouble = chosen ? routeTrouble(chosen.ready) : null;
  const ids: string[] = HARNESSES.map((h) => h.id);
  const harnesses =
    declared.harness === undefined || ids.includes(declared.harness)
      ? ids
      : [...ids, declared.harness];
  // A list is offered where a route names it or garam knows the engine's.
  const listed = routed ? chosen !== undefined : models.length > 0;
  const words: ModelPickerWords = {
    choose: t("orgBots.modelChoose"),
    search: t("orgBots.modelSearch"),
    none: t("orgBots.modelNone"),
    recommended: t("orgBots.modelRecommended"),
    other: t("orgBots.modelOther"),
    gone: (name) => t("orgBots.modelGone", { model: name }),
  };
  const unavailable =
    down && trouble !== null
      ? Object.fromEntries(
          models.map((id) => [id, t(trouble.key, trouble.values)]),
        )
      : undefined;

  return (
    <>
      <label className="flex flex-col gap-1">
        <span>{t("orgBots.harness")}</span>
        <select
          name="harness"
          value={harness}
          onChange={(event) => engine.setHarness(event.target.value)}
          disabled={!hydrated}
          className={SELECT}
        >
          {harnesses.map((id) => (
            <option key={id} value={id}>
              {id}
            </option>
          ))}
        </select>
      </label>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1">{t("orgBots.auth")}</legend>
        {(
          [
            ["apiKey", "orgBots.authApiKey", "orgBots.authApiKeyHint"],
            [
              "subscription",
              "orgBots.authSubscription",
              "orgBots.authSubscriptionHint",
            ],
          ] as const
        ).map(([value, label, hint]) => (
          <label key={value} className="flex items-start gap-2">
            <input
              type="radio"
              name="auth"
              value={value}
              checked={auth === value}
              onChange={() => engine.setAuth(value)}
              disabled={!hydrated}
              className="mt-1"
            />
            <span className="flex flex-col">
              <span>{t(label)}</span>
              <span className="text-muted-foreground">{t(hint)}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {routed && usable.length === 1 && (
        <>
          <input type="hidden" name="account" value={chosen?.name} />
          {trouble !== null && (
            <span role="status" className="text-warn">
              {t(trouble.key, trouble.values)}
            </span>
          )}
        </>
      )}
      {routed && usable.length > 1 && (
        <div className="flex flex-col gap-1">
          <label htmlFor="org-bot-route">{t("orgBots.route")}</label>
          <select
            id="org-bot-route"
            name="account"
            value={chosen?.name}
            onChange={(event) => engine.setRoute(event.target.value)}
            disabled={!hydrated}
            aria-describedby="org-bot-route-hint"
            className={SELECT}
          >
            {usable.map((r) => (
              <option key={r.name} value={r.name}>
                {r.name}
              </option>
            ))}
          </select>
          <span id="org-bot-route-hint" className="text-muted-foreground">
            {t("orgBots.routeHint")}
          </span>
          {trouble !== null && (
            <span role="status" className="text-warn">
              {t(trouble.key, trouble.values)}
            </span>
          )}
        </div>
      )}
      {listed ? (
        <FormField label={t("orgBots.model")}>
          {(control) => (
            <ModelPicker
              {...control}
              name="model"
              models={models}
              unavailable={unavailable}
              value={model}
              onChange={engine.setModel}
              was={routed ? declared.model : undefined}
              unset={routed ? undefined : t("orgBots.modelEngine")}
              words={words}
              disabled={!hydrated}
            />
          )}
        </FormField>
      ) : (
        (!routed || !engine.known) && (
          <FormField
            label={t("orgBots.model")}
            hint={t("orgBots.modelHintAny")}
          >
            {(control) => (
              <Input
                {...control}
                key={`${instance}/${harness}`}
                name="model"
                defaultValue={declared.model ?? ""}
                required={routed}
                autoComplete="off"
                disabled={!hydrated}
              />
            )}
          </FormField>
        )
      )}
    </>
  );
}
