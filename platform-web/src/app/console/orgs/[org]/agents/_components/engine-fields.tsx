"use client";

import { useState } from "react";

import { FormField } from "@garam/design/components/form-field";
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
  /** The model offered first where nothing is declared yet. */
  preferred?: string,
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
  return {
    harness,
    setHarness,
    auth,
    setAuth,
    setRoute: (name: string) => setPicked({ instance, route: name }),
    instance,
    preferred,
    declared,
    known: routes !== null,
    here,
    usable,
    routed: auth === "apiKey",
    chosen: usable.find((r) => r.name === route) ?? usable[0],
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
  const { instance, preferred } = engine;
  const trouble = chosen ? routeTrouble(chosen.ready) : null;
  const ids: string[] = HARNESSES.map((h) => h.id);
  const harnesses =
    declared.harness === undefined || ids.includes(declared.harness)
      ? ids
      : [...ids, declared.harness];
  // The declared model stays where the chosen route allows it.
  const model =
    routed && chosen
      ? declared.model && chosen.allowedModels.includes(declared.model)
        ? declared.model
        : defaultModel(chosen.allowedModels, preferred)
      : (declared.model ?? "");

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
      {routed && usable.length > 0 && (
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
      <FormField
        label={t("orgBots.model")}
        hint={
          routed && chosen ? t("orgBots.modelHint") : t("orgBots.modelHintAny")
        }
      >
        {(control) => (
          <Input
            {...control}
            key={`${instance}/${routed && chosen ? chosen.name : ""}`}
            name="model"
            list={routed && chosen ? "org-bot-models" : undefined}
            defaultValue={model}
            required={routed}
            autoComplete="off"
            disabled={!hydrated}
          />
        )}
      </FormField>
      {routed && chosen && (
        <datalist id="org-bot-models">
          {chosen.allowedModels.map((name) => (
            <option key={name} value={name} />
          ))}
        </datalist>
      )}
    </>
  );
}

/**
 * The model a route starts on: the preferred one, else another Sonnet,
 * else the route's first. Nothing is preferred for a declared bot.
 */
function defaultModel(allowed: string[], preferred?: string) {
  if (preferred === undefined) return allowed[0];
  if (allowed.includes(preferred)) return preferred;
  return allowed.find((name) => name.includes("sonnet")) ?? allowed[0];
}
