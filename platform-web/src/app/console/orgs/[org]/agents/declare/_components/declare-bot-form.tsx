"use client";

import { Check } from "lucide-react";
import Link from "next/link";
import { useActionState, useState } from "react";

import { Banner } from "@garam/design/components/banner";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { declareBot, type DeclareBotState } from "@/features/orgs/actions";
import type { BotPlace, ModelKey } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

const idle: DeclareBotState = { status: "idle" };

/** The harnesses garam knows, each with the model API a key of it is for. */
const HARNESSES = [
  { id: "claude-code", provider: "anthropic" },
  { id: "codex", provider: "openai" },
] as const;

type Harness = (typeof HARNESSES)[number]["id"];
type Auth = "apiKey" | "subscription";

const SELECT = "h-8 rounded-md border bg-background px-2";

/**
 * Declares a Bot of the organization on one of its places (garam-bot
 * ADR 0097 decision 4). Its engine reaches its model with an API key
 * unless the person picks a subscription. On the default cluster the
 * key is one of the organization's model keys, the model route, and
 * where it holds none the form says to register one first and does not
 * submit; garam refuses the same with `no_model_route`, which reads the
 * same sentence. Elsewhere the cluster's own accounts are named.
 */
export function DeclareBotForm({
  org,
  places,
  keys,
}: {
  org: string;
  places: BotPlace[];
  /**
   * The organization's model keys sealed for the default cluster, or
   * null where they could not be read: nothing is then blocked ahead,
   * the route is typed, and garam's refusal says what is missing.
   */
  keys: ModelKey[] | null;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(declareBot, idle);
  const hydrated = useHydrated();
  const [placeKey, setPlaceKey] = useState(keyOf(places[0]));
  const [harness, setHarness] = useState<Harness>("claude-code");
  const [auth, setAuth] = useState<Auth>("apiKey");
  const [route, setRoute] = useState("");

  const place = places.find((p) => keyOf(p) === placeKey) ?? places[0];
  const provider = HARNESSES.find((h) => h.id === harness)?.provider;
  const known = keys !== null;
  const usable = (keys ?? []).filter((key) => key.provider === provider);
  const routed = place.defaultCluster && auth === "apiKey";
  const chosen = usable.find((key) => key.name === route) ?? usable[0];
  // The default cluster refuses a key-auth Bot with no model route.
  const blocked = routed && known && usable.length === 0;
  const noRoute =
    (routed && keys?.length === 0) || state.status === "noModelRoute";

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
              <Link href={`/console/orgs/${org}/settings`}>
                {t("orgBots.modelKeysLink")}
              </Link>
            </Button>
          }
        />
      )}
      {routed && keys !== null && keys.length > 0 && usable.length === 0 && (
        <Banner tone="warn" title={t("orgBots.noKeyForEngine", { harness })} />
      )}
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
                {p.defaultCluster
                  ? t("orgBots.defaultCluster", { name: p.name })
                  : p.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {place.defaultCluster ? (
        // The default cluster's connector applies a bot only in its
        // organization's namespace (lib/grn NamespaceOf).
        <input type="hidden" name="namespace" value={`org-${org}`} />
      ) : (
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
        <label className="flex flex-col gap-1">
          <span>{t("orgBots.route")}</span>
          <select
            name="account"
            value={chosen?.name}
            onChange={(event) => setRoute(event.target.value)}
            disabled={!hydrated}
            className={SELECT}
          >
            {usable.map((key) => (
              <option key={key.name} value={key.name}>
                {key.name}
              </option>
            ))}
          </select>
          <span className="text-muted-foreground">
            {t("orgBots.routeHint")}
          </span>
        </label>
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
      {!place.defaultCluster && auth === "apiKey" && (
        <FormField
          label={t("orgBots.accounts")}
          hint={t("orgBots.accountsHint")}
        >
          {(control) => (
            <Input
              {...control}
              name="account"
              autoComplete="off"
              disabled={!hydrated}
            />
          )}
        </FormField>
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
