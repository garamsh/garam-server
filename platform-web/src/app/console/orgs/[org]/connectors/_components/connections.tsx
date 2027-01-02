"use client";

import { Check, Loader2 } from "lucide-react";
import { useRouter } from "next/navigation";
import { useActionState, useEffect, useRef, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";
import { Input } from "@garam/design/ui/input";
import { LocalTime } from "@/components/local-time";
import {
  beginConnection,
  deleteConnection,
  putConnectionAllowList,
  startConnection,
  type BeginConnectionState,
  type ConnectionWriteState,
  type StartConnectionState,
} from "@/features/orgs/actions";
import type { Bot, Connection, ConnectionProvider } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { slugFromGrn } from "@/lib/grn";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { onConnectEnd } from "./connect-result";

const idleStart: StartConnectionState = { status: "idle" };
const idleWrite: ConnectionWriteState = { status: "idle" };

/**
 * What a person is told of a service's own consent page before they are
 * sent there. A provider that says neither has nothing told.
 */
export function ConsentNotes({
  provider,
}: {
  provider: ConnectionProvider | undefined;
}) {
  const t = useTranslator();
  const name = { name: provider?.displayName ?? "" };
  return (
    <>
      {provider?.slackApp && (
        <p className="text-muted-foreground">{t("slackChannels.sends")}</p>
      )}
      {provider?.everyScope && (
        <p className="text-muted-foreground">
          {t("connections.everyScope", name)}
        </p>
      )}
      {provider?.chosenThereForEveryone && (
        <p className="text-muted-foreground">
          {t("connections.chosenThere", name)}
        </p>
      )}
    </>
  );
}

/**
 * What a connection's row unfolds: what garam keeps beside its tokens,
 * which never reach the console, and, for whoever may change it, the
 * controls that do: connect it again, connect another account of the
 * same service, disconnect it and choose the bots it serves (ADR-0342).
 *
 * `bots` is absent where garam did not answer them; the choice of bots
 * is then left as it is rather than offered from a partial list.
 */
export function ConnectionDetails({
  org,
  locale,
  connection,
  provider,
  bots,
  canWrite,
  connectedBy,
}: {
  org: string;
  locale: Locale;
  connection: Connection;
  /** Undefined where garam no longer offers the connection's service. */
  provider: ConnectionProvider | undefined;
  bots: Bot[] | undefined;
  canWrite: boolean;
  /** Who connected it, by name. */
  connectedBy: string;
}) {
  const t = useTranslator();
  const lapsed = connection.status === "reconnect_needed";
  const { allBots, bots: chosen } = connection.allowList;
  return (
    <div className="flex max-w-3xl flex-col gap-3">
      {canWrite && (
        <div className="flex flex-wrap items-center gap-2">
          {/* A lapsed one is connected again from its row. */}
          {!lapsed && (
            <Reconnect
              org={org}
              name={connection.name}
              provider={connection.provider}
            />
          )}
          {/* garam's Slack app takes one workspace. */}
          {provider && !provider.slackApp && (
            <ConnectDialog org={org} provider={provider} another />
          )}
          <Disconnect org={org} name={connection.name} />
        </div>
      )}
      {provider?.personOnly && (
        <p className="text-muted-foreground">{t("connections.personOnly")}</p>
      )}
      {canWrite && <ConsentNotes provider={provider} />}
      {lapsed && (
        <p className="text-muted-foreground">
          {t("connections.reconnectNeededHint")}
        </p>
      )}
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
        <dt className="text-muted-foreground">{t("connections.provider")}</dt>
        <dd>{provider?.displayName ?? connection.provider}</dd>
        <dt className="text-muted-foreground">{t("connections.scopes")}</dt>
        <dd className="break-words">
          {connection.scopes.length > 0
            ? connection.scopes.join(" ")
            : t("connections.noScopes")}
        </dd>
        <dt className="text-muted-foreground">
          {t("connections.connectedBy")}
        </dt>
        <dd>{connectedBy}</dd>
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
    </div>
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
    refuseUnsent(putConnectionAllowList),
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
export function Reconnect({
  org,
  name,
  provider,
  primary = false,
}: {
  org: string;
  name: string;
  provider: string;
  primary?: boolean;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    refuseUnsent(startConnection),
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
        size="sm"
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
    refuseUnsent(deleteConnection),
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

/**
 * Connects a service under a name, through the service's consent, in a
 * tab of its own so that this one says how it goes. The name offered is
 * the service's own, save for another account of one already
 * connected.
 */
export function ConnectDialog({
  org,
  provider,
  another = false,
}: {
  org: string;
  provider: ConnectionProvider;
  another?: boolean;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button
          variant="outline"
          size="sm"
          disabled={!hydrated}
          aria-label={
            another
              ? undefined
              : t("connections.connectNamed", { name: provider.displayName })
          }
        >
          {another ? t("connections.another") : t("connections.connect")}
        </Button>
      </DialogTrigger>
      <DialogContent aria-describedby={undefined}>
        <ConnectForm
          org={org}
          provider={provider}
          defaultName={another ? "" : provider.id}
          onClose={() => setOpen(false)}
        />
      </DialogContent>
    </Dialog>
  );
}

const idleBegin: BeginConnectionState = { status: "idle" };

// The tab a consent page opens in. A tab the browser did not open leaves
// nothing to follow: the waiting dialog offers a press of its own.
function openBeside(url = ""): Window | null {
  const beside = window.open(url, "_blank");
  // The service's page gets no handle on this one.
  if (beside) beside.opener = null;
  return beside;
}

function ConnectForm({
  org,
  provider,
  defaultName,
  onClose,
}: {
  org: string;
  provider: ConnectionProvider;
  defaultName: string;
  onClose: () => void;
}) {
  const t = useTranslator();
  const router = useRouter();
  const beside = useRef<Window | null>(null);
  const [state, formAction, pending] = useActionState(
    refuseUnsent(beginConnection),
    idleBegin,
  );
  const hydrated = useHydrated();
  const [name, setName] = useState(defaultName);
  const [ended, setEnded] = useState<"denied" | "failed">();
  const waiting = state.status === "consent" && ended === undefined;
  const asked = name.trim();

  // The tab the press opened goes to the consent page, or is closed
  // where garam answered none.
  useEffect(() => {
    if (state.status === "consent") {
      if (beside.current) beside.current.location.href = state.url;
    } else if (state.status !== "idle") {
      beside.current?.close();
    }
  }, [state]);

  useEffect(() => {
    if (state.status !== "consent") return;
    return onConnectEnd((said) => {
      if (said.org !== org || said.name !== asked) return;
      if (said.result === "connected") {
        onClose();
        router.refresh();
      } else {
        setEnded(said.result);
      }
    });
  }, [state.status, org, asked, onClose, router]);

  const submit = () => {
    // Opened on the press itself, which a browser asks of a new tab.
    beside.current = openBeside();
    setEnded(undefined);
  };
  const title = (
    <DialogHeader>
      <DialogTitle>
        {t("connections.connectNamed", { name: provider.displayName })}
      </DialogTitle>
    </DialogHeader>
  );
  const error =
    state.status === "invalid"
      ? t("connections.invalid")
      : state.status === "error"
        ? state.message
        : undefined;
  return (
    <form action={formAction} onSubmit={submit} className="flex flex-col gap-4">
      {title}
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="provider" value={provider.id} />
      {state.status === "consent" ? (
        <input type="hidden" name="name" value={asked} />
      ) : (
        <FormField
          label={t("connections.name")}
          hint={t("connections.nameHint")}
          error={error}
        >
          {(control) => (
            <Input
              {...control}
              name="name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              autoComplete="off"
              required
              disabled={!hydrated}
            />
          )}
        </FormField>
      )}
      <ConsentNotes provider={provider} />
      {state.status === "consent" &&
        (ended ? (
          <p role="alert">
            {t(`connections.ended.${ended}`, { name: provider.displayName })}
          </p>
        ) : (
          <>
            <p>{t("connections.signIn", { name: provider.displayName })}</p>
            <p
              role="status"
              className="flex items-center gap-2 text-muted-foreground"
            >
              <Loader2 aria-hidden className="size-4 animate-spin" />
              {t("connections.waiting", { name: provider.displayName })}
            </p>
          </>
        ))}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {ended ? t("connections.close") : t("shared.cancel")}
        </Button>
        {waiting ? (
          <Button type="button" onClick={() => openBeside(state.url)}>
            {t("connections.openAgain", { name: provider.displayName })}
          </Button>
        ) : (
          <Button type="submit" disabled={!hydrated || pending}>
            {pending
              ? t("connections.connecting")
              : ended
                ? t("connections.tryAgain")
                : t("connections.connect")}
          </Button>
        )}
      </DialogFooter>
    </form>
  );
}
