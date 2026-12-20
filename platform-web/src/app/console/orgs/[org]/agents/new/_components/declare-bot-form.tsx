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
import { ROUTE_GUIDE, routeTrouble } from "@/lib/model-route-state";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

const idle: DeclareBotState = { status: "idle" };

/** The harnesses garam knows, each with the model API it calls. */
const HARNESSES = [
  { id: "claude-code", provider: "anthropic" },
  { id: "codex", provider: "openai" },
] as const;

type Harness = (typeof HARNESSES)[number]["id"];
type Auth = "apiKey" | "subscription";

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
 * The bot gets one workspace, `main`, living as long as the bot, of a
 * WorkspaceClass its cluster reported: without one the bot runs no
 * engine. Where the cluster reported several the person picks one,
 * `standard` first where it is among them.
 */
export function DeclareBotForm({
  org,
  places,
  routes,
  classes,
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
   * The model routes the organization's clusters reported, or null
   * where they could not be read: nothing is then blocked ahead, the
   * route is typed, and garam's refusal says what is missing.
   */
  routes: ModelRoute[] | null;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(declareBot, idle);
  const hydrated = useHydrated();
  const [placeKey, setPlaceKey] = useState(keyOf(places[0]));
  const [harness, setHarness] = useState<Harness>("claude-code");
  const [auth, setAuth] = useState<Auth>("apiKey");
  const [route, setRoute] = useState("");

  const place = places.find((p) => keyOf(p) === placeKey) ?? places[0];
  const reported = classes?.[keyOf(place)] ?? [];
  const classChoices = reported.length > 0 ? reported : [DEFAULT_CLASS];
  const defaultClass = classChoices.includes(DEFAULT_CLASS)
    ? DEFAULT_CLASS
    : classChoices[0];
  const provider = HARNESSES.find((h) => h.id === harness)?.provider;
  const known = routes !== null;
  // A place's routes are those its own cluster reported, so a bot never
  // names another cluster's, or another organization's.
  const here = (routes ?? []).filter((r) =>
    r.instanceGrn.endsWith(`/instance/${place.instance}`),
  );
  const usable = here.filter((r) => r.provider === provider);
  const routed = auth === "apiKey";
  const chosen = usable.find((r) => r.name === route) ?? usable[0];
  const trouble = chosen ? routeTrouble(chosen.ready) : null;
  // garam refuses a key-auth Bot with no model route for its engine.
  const blocked = routed && known && usable.length === 0;
  const noRoute =
    (routed && known && here.length === 0) || state.status === "noModelRoute";

  return (
    <form action={formAction} className="flex max-w-2xl flex-col gap-4">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="installation" value={place.installation} />
      <input type="hidden" name="instance" value={place.instance} />
      {noRoute && (
        <Banner
          tone="warn"
          title={t("orgBots.noModelRoute")}
          action={
            <Button asChild size="sm" variant="outline">
              <a href={ROUTE_GUIDE} target="_blank" rel="noreferrer">
                {t("orgBots.routesGuide")}
              </a>
            </Button>
          }
        />
      )}
      {routed && here.length > 0 && usable.length === 0 && (
        <Banner tone="warn" title={t("orgBots.noKeyForEngine", { harness })} />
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
      {places.length > 1 && (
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
                {p.name}
              </option>
            ))}
          </select>
        </label>
      )}
      <FormField
        label={t("orgBots.namespace")}
        hint={t("orgBots.namespaceHint")}
      >
        {(control) => (
          <Input
            {...control}
            key={placeKey}
            name="namespace"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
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
      {routed && !known && (
        <FormField label={t("orgBots.route")} hint={t("orgBots.routeHint")}>
          {(control) => (
            <Input
              {...control}
              name="account"
              autoComplete="off"
              required
              disabled={!hydrated}
            />
          )}
        </FormField>
      )}
      {/* The engine and its model keep their defaults unless opened. */}
      <details
        open={(routed && !known) || undefined}
        className="rounded-lg border px-3 py-2 [&[open]]:pb-4"
      >
        <summary className="cursor-pointer rounded-md py-1 text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
          {t("orgBots.engineSection")}
        </summary>
        <div className="mt-3 flex flex-col gap-4">
          <label className="flex flex-col gap-1">
            <span>{t("orgBots.harness")}</span>
            <select
              name="harness"
              value={harness}
              onChange={(event) => setHarness(event.target.value as Harness)}
              disabled={!hydrated}
              className={SELECT}
            >
              {HARNESSES.map((h) => (
                <option key={h.id} value={h.id}>
                  {h.id}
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
                  onChange={() => setAuth(value)}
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
                onChange={(event) => setRoute(event.target.value)}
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
              routed && chosen
                ? t("orgBots.modelHint")
                : t("orgBots.modelHintAny")
            }
          >
            {(control) => (
              <Input
                {...control}
                key={routed && chosen ? chosen.name : "any"}
                name="model"
                list={routed && chosen ? "org-bot-models" : undefined}
                defaultValue={routed && chosen ? chosen.allowedModels[0] : ""}
                required={routed}
                autoComplete="off"
                disabled={!hydrated}
              />
            )}
          </FormField>
          {routed && chosen && (
            <datalist id="org-bot-models">
              {chosen.allowedModels.map((model) => (
                <option key={model} value={model} />
              ))}
            </datalist>
          )}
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
              href={`/console/orgs/${org}/apps/${state.installation}/${state.instance}`}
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
