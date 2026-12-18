"use client";

import { Check } from "lucide-react";
import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Badge } from "@garam/design/ui/badge";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { LocalTime } from "@/components/local-time";
import {
  deleteConnection,
  putConnectionAllowList,
  startConnection,
  type ConnectionWriteState,
  type StartConnectionState,
} from "@/features/orgs/actions";
import type { Bot, Connection, ConnectionProvider } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { slugFromGrn } from "@/lib/grn";
import { useTranslator } from "@/lib/messages/locale-context";

const idleStart: StartConnectionState = { status: "idle" };
const idleWrite: ConnectionWriteState = { status: "idle" };

/**
 * The organization's app connections and, for whoever may change them,
 * the controls that do: connect an app, connect one again, choose the
 * bots it serves and disconnect it (ADR-0342). A connection's tokens
 * never reach the console; what it shows is what garam keeps beside
 * them.
 *
 * `bots` is absent where garam did not answer them; the choice of bots
 * is then left as it is rather than offered from a partial list.
 */
export function Connections({
  org,
  locale,
  connections,
  providers,
  bots,
  canWrite,
}: {
  org: string;
  locale: Locale;
  connections: Connection[];
  providers: ConnectionProvider[];
  bots: Bot[] | undefined;
  canWrite: boolean;
}) {
  const t = useTranslator();
  const displayName = (id: string) =>
    providers.find((provider) => provider.id === id)?.displayName ?? id;
  return (
    <div className="flex max-w-3xl flex-col gap-6">
      {connections.length === 0 ? (
        <p role="note" className="text-muted-foreground">
          {t("connections.none")}
        </p>
      ) : (
        <ul aria-label={t("connections.title")} className="flex flex-col gap-4">
          {connections.map((connection) => (
            <li key={connection.name}>
              <ConnectionCard
                org={org}
                locale={locale}
                connection={connection}
                providerName={displayName(connection.provider)}
                bots={bots}
                canWrite={canWrite}
              />
            </li>
          ))}
        </ul>
      )}
      {canWrite &&
        (providers.length === 0 ? (
          <p className="text-muted-foreground">
            {t("connections.noProviders")}
          </p>
        ) : (
          <ConnectForm org={org} providers={providers} />
        ))}
    </div>
  );
}

function ConnectionCard({
  org,
  locale,
  connection,
  providerName,
  bots,
  canWrite,
}: {
  org: string;
  locale: Locale;
  connection: Connection;
  providerName: string;
  bots: Bot[] | undefined;
  canWrite: boolean;
}) {
  const t = useTranslator();
  const lapsed = connection.status === "reconnect_needed";
  const { allBots, bots: chosen } = connection.allowList;
  return (
    <article className="flex flex-col gap-3 rounded-xl border p-4">
      <header className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-lg font-semibold">{connection.name}</h2>
          <Badge variant={lapsed ? "destructive" : "default"}>
            {lapsed
              ? t("connections.reconnectNeeded")
              : t("connections.connected")}
          </Badge>
        </div>
        {canWrite && (
          <div className="flex flex-wrap items-center gap-2">
            <Reconnect
              org={org}
              name={connection.name}
              provider={connection.provider}
              primary={lapsed}
            />
            <Disconnect org={org} name={connection.name} />
          </div>
        )}
      </header>
      {lapsed && (
        <p className="text-muted-foreground">
          {t("connections.reconnectNeededHint")}
        </p>
      )}
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
        <dt className="text-muted-foreground">{t("connections.provider")}</dt>
        <dd>{providerName}</dd>
        <dt className="text-muted-foreground">{t("connections.scopes")}</dt>
        <dd className="break-words">
          {connection.scopes.length > 0
            ? connection.scopes.join(" ")
            : t("connections.noScopes")}
        </dd>
        <dt className="text-muted-foreground">
          {t("connections.connectedBy")}
        </dt>
        <dd>{slugFromGrn(connection.connectedBy)}</dd>
        <dt className="text-muted-foreground">
          {t("connections.connectedAt")}
        </dt>
        <dd>
          <LocalTime value={connection.connectedAt} locale={locale} />
        </dd>
        <dt className="text-muted-foreground">{t("connections.allowed")}</dt>
        <dd>
          {allBots
            ? t("connections.allowedAll")
            : chosen.length === 0
              ? t("connections.allowedNone")
              : t("connections.allowedSome", { count: String(chosen.length) })}
        </dd>
      </dl>
      {canWrite &&
        (bots === undefined ? (
          <p className="text-muted-foreground">{t("connections.botsUnread")}</p>
        ) : (
          <AllowListForm
            org={org}
            name={connection.name}
            allBots={allBots}
            chosen={chosen}
            bots={bots}
          />
        ))}
    </article>
  );
}

/**
 * Chooses which bots may be given the connection's token: every bot of
 * the organization, or the ones ticked. A bot chosen before that the
 * organization no longer declares stays chosen until it is unticked.
 */
function AllowListForm({
  org,
  name,
  allBots,
  chosen,
  bots,
}: {
  org: string;
  name: string;
  allBots: boolean;
  chosen: string[];
  bots: Bot[];
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    putConnectionAllowList,
    idleWrite,
  );
  const hydrated = useHydrated();
  const [scope, setScope] = useState<"all" | "chosen">(
    allBots ? "all" : "chosen",
  );
  const known = new Set(bots.map((bot) => bot.grn));
  const choices = [
    ...bots,
    ...chosen
      .filter((grn) => !known.has(grn))
      .map((grn) => ({ grn, name: slugFromGrn(grn) })),
  ];
  return (
    <form action={formAction} className="flex flex-col gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="name" value={name} />
      <fieldset className="flex flex-col gap-2" disabled={!hydrated}>
        <legend className="font-medium">
          {t("connections.allowListTitle")}
        </legend>
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="scope"
            value="all"
            checked={scope === "all"}
            onChange={() => setScope("all")}
          />
          {t("connections.allowAll")}
        </label>
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="scope"
            value="chosen"
            checked={scope === "chosen"}
            onChange={() => setScope("chosen")}
          />
          {t("connections.allowChosen")}
        </label>
        {scope === "chosen" &&
          (choices.length === 0 ? (
            <p className="ps-6 text-muted-foreground">
              {t("connections.noBots")}
            </p>
          ) : (
            <ul className="flex flex-col gap-1 ps-6">
              {choices.map((bot) => (
                <li key={bot.grn}>
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      name="bot"
                      value={bot.grn}
                      defaultChecked={chosen.includes(bot.grn)}
                    />
                    {bot.name}
                  </label>
                </li>
              ))}
            </ul>
          ))}
      </fieldset>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" variant="outline" disabled={!hydrated || pending}>
          {pending
            ? t("connections.savingAllowList")
            : t("connections.saveAllowList")}
        </Button>
        {state.status === "saved" && (
          <span
            role="status"
            className="flex items-center gap-1 text-muted-foreground"
          >
            <Check aria-hidden className="size-4 text-ok" />
            {t("connections.allowListSaved")}
          </span>
        )}
        {state.status === "error" && (
          <span role="alert" className="text-destructive">
            {state.message}
          </span>
        )}
      </div>
    </form>
  );
}

/** Connects the app again under the name it has, through its consent. */
function Reconnect({
  org,
  name,
  provider,
  primary,
}: {
  org: string;
  name: string;
  provider: string;
  primary: boolean;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    startConnection,
    idleStart,
  );
  const hydrated = useHydrated();
  return (
    <form action={formAction} className="flex items-center gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="name" value={name} />
      <input type="hidden" name="provider" value={provider} />
      {state.status === "error" && (
        <span role="alert" className="text-destructive">
          {state.message}
        </span>
      )}
      <Button
        type="submit"
        variant={primary ? "default" : "outline"}
        disabled={!hydrated || pending}
        aria-label={t("connections.reconnectLabel", { name })}
      >
        {pending ? t("connections.connecting") : t("connections.reconnect")}
      </Button>
    </form>
  );
}

function Disconnect({ org, name }: { org: string; name: string }) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    deleteConnection,
    idleWrite,
  );
  const hydrated = useHydrated();
  return (
    <form action={formAction} className="flex items-center gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="name" value={name} />
      {state.status === "error" && (
        <span role="alert" className="text-destructive">
          {state.message}
        </span>
      )}
      <Button
        type="submit"
        variant="outline"
        disabled={!hydrated || pending}
        aria-label={t("connections.disconnectLabel", { name })}
      >
        {pending ? t("connections.disconnecting") : t("connections.disconnect")}
      </Button>
    </form>
  );
}

/** Starts connecting an app under a name, through the app's consent. */
function ConnectForm({
  org,
  providers,
}: {
  org: string;
  providers: ConnectionProvider[];
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    startConnection,
    idleStart,
  );
  const hydrated = useHydrated();
  const error =
    state.status === "invalid"
      ? t("connections.invalid")
      : state.status === "error"
        ? state.message
        : undefined;
  return (
    <form action={formAction} className="flex flex-col gap-3">
      <h2 className="font-medium">{t("connections.formTitle")}</h2>
      <input type="hidden" name="org" value={org} />
      <label className="flex flex-col gap-1">
        <span>{t("connections.chooseProvider")}</span>
        <select
          name="provider"
          defaultValue={providers[0]?.id}
          disabled={!hydrated}
          className="h-8 rounded-md border bg-background px-2"
        >
          {providers.map((provider) => (
            <option key={provider.id} value={provider.id}>
              {provider.displayName}
            </option>
          ))}
        </select>
      </label>
      <FormField
        label={t("connections.name")}
        hint={t("connections.nameHint")}
        error={error}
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
      <div>
        <Button type="submit" disabled={!hydrated || pending}>
          {pending ? t("connections.connecting") : t("connections.connect")}
        </Button>
      </div>
    </form>
  );
}
