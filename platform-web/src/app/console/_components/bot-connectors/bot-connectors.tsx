"use client";

import { Ban, Plus, X } from "lucide-react";
import Link from "next/link";
import { startTransition, useActionState, useState } from "react";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@garam/design/ui/alert-dialog";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import type { BotConnection } from "@/features/orgs";
import {
  removeBotConnection,
  setBotAnswerer,
  setBotConnection,
  type BotConnectorState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { orgHref } from "../navigation";
import type { BotConnectorsRead } from "./read";

const idle: BotConnectorState = { status: "idle" };

type Ready = Extract<BotConnectorsRead, { status: "ok" }>;

/**
 * The connections a bot has, with one choice each, and who its asks go
 * to (ADR-0477 decisions 5 and 8, ADR-0483 decisions 1 and 14).
 */
export function BotConnectors({
  org,
  bot,
  read,
}: {
  org: string;
  bot: string;
  read: BotConnectorsRead;
}) {
  const t = useTranslator();
  if (read.status === "unreachable") {
    return <p role="alert">{t("connections.bot.unread")}</p>;
  }
  const { connections, services, answerer } = read;
  const serviceOf = (c: BotConnection) => services[c.provider] ?? c.provider;
  const given = connections.filter((c) => c.given);
  // A connection whose service asks to be named where its content is
  // shown is not offered here: this screen draws no such line.
  const addable = connections.filter((c) => !c.given && !c.attribution);
  const unanswered =
    answerer !== null &&
    !answerer.answerer &&
    given.some((c) => c.value !== undefined && c.value !== "allow");
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      <section
        aria-labelledby="bot-connectors-title"
        className="flex flex-col gap-2"
      >
        <h3 id="bot-connectors-title" className="font-medium">
          {t("connections.title")}
        </h3>
        {given.length > 0 ? (
          <ul
            aria-labelledby="bot-connectors-title"
            className="flex flex-col divide-y rounded-md border"
          >
            {given.map((c) => (
              <ConnectionRow
                key={c.connection}
                org={org}
                bot={bot}
                connection={c}
                service={serviceOf(c)}
              />
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground">
            {connections.length === 0
              ? t("connections.bot.noneAllowed")
              : t("connections.bot.none")}
          </p>
        )}
        {addable.length > 0 && (
          <AddConnection
            org={org}
            bot={bot}
            choices={addable}
            serviceOf={serviceOf}
          />
        )}
      </section>
      {answerer !== null && (
        <Answerer org={org} bot={bot} read={read} warn={unanswered} />
      )}
    </div>
  );
}

// An account is said where it tells more than the service's name.
function accountOf(c: BotConnection, service: string): string | undefined {
  if (c.account) return c.account;
  return c.connection.toLowerCase() === service.toLowerCase()
    ? undefined
    : c.connection;
}

// Two connections of one service are told apart by their names.
function namedAs(c: BotConnection, service: string): string {
  return c.connection.toLowerCase() === service.toLowerCase()
    ? service
    : `${service} (${c.connection})`;
}

function useWrite(
  action: (
    state: BotConnectorState,
    formData: FormData,
  ) => Promise<BotConnectorState>,
  fields: Record<string, string>,
) {
  const [state, dispatch, pending] = useActionState(refuseUnsent(action), idle);
  const send = (more: Record<string, string> = {}) => {
    const data = new FormData();
    for (const [key, value] of Object.entries({ ...fields, ...more })) {
      data.set(key, value);
    }
    startTransition(() => dispatch(data));
  };
  return { state, pending, send };
}

function Failure({ state }: { state: BotConnectorState }) {
  return state.status === "error" ? (
    <span role="alert" className="text-destructive">
      {state.message}
    </span>
  ) : null;
}

function ConnectionRow({
  org,
  bot,
  connection,
  service,
}: {
  org: string;
  bot: string;
  connection: BotConnection;
  service: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const fields = { org, bot, connection: connection.connection };
  const value = useWrite(setBotConnection, fields);
  const remove = useWrite(removeBotConnection, fields);
  const account = accountOf(connection, service);
  const name = namedAs(connection, service);
  const { unusable, noValue } = connection;
  // A value this screen does not know is shown as `ask`.
  const chosen = connection.value === "allow" ? "allow" : "ask";
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 p-3">
      <div className="flex min-w-0 basis-full flex-col sm:basis-40">
        <span className="font-medium wrap-anywhere">{service}</span>
        {account && (
          <span className="text-muted-foreground wrap-anywhere">{account}</span>
        )}
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        {unusable === "reconnect_needed" ? (
          <span className="text-destructive">
            {t("connections.bot.reconnect")}
          </span>
        ) : unusable === "blocked" ? (
          <span className="flex items-center gap-1.5 text-muted-foreground">
            <Ban aria-hidden className="size-4 shrink-0" />
            {t("connections.bot.blocked")}
          </span>
        ) : unusable !== undefined ? (
          <span className="text-muted-foreground">
            {t("connections.bot.unusable")}
          </span>
        ) : noValue !== undefined ? (
          <span className="text-muted-foreground">
            {noValue === "shell"
              ? t("connections.bot.shell")
              : t("connections.bot.noAsk")}
          </span>
        ) : null}
        {connection.personOnly && (
          <span className="text-muted-foreground">
            {t("connections.personOnly")}
          </span>
        )}
        <Failure state={value.state} />
        <Failure state={remove.state} />
      </div>
      <div className="ms-auto flex items-center gap-2">
        {unusable === "reconnect_needed" ? (
          <Button asChild variant="outline" size="sm">
            <Link href={orgHref(org, "connectors")}>
              {t("connections.bot.open")}
            </Link>
          </Button>
        ) : unusable === undefined && noValue === undefined ? (
          <Select
            value={chosen}
            onValueChange={(next) => value.send({ value: next })}
            disabled={!hydrated || value.pending}
          >
            <SelectTrigger
              aria-label={t("connections.bot.valueOf", { name })}
              className="w-40"
            >
              <SelectValue>{t(`connections.bot.${chosen}`)}</SelectValue>
            </SelectTrigger>
            <SelectContent position="popper" align="end" className="w-72">
              {(["allow", "ask"] as const).map((each) => (
                <SelectItem key={each} value={each} className="py-2">
                  <span className="flex flex-col items-start whitespace-normal">
                    <span className="font-medium">
                      {t(`connections.bot.${each}`)}
                    </span>
                    <span className="text-muted-foreground">
                      {t(`connections.bot.${each}Hint`)}
                    </span>
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("connections.bot.removeNamed", { name })}
          disabled={!hydrated || remove.pending}
          onClick={() => remove.send()}
        >
          <X aria-hidden />
        </Button>
      </div>
    </li>
  );
}

function AddConnection({
  org,
  bot,
  choices,
  serviceOf,
}: {
  org: string;
  bot: string;
  choices: BotConnection[];
  serviceOf: (c: BotConnection) => string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const add = useWrite(setBotConnection, { org, bot });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="outline"
            size="sm"
            disabled={!hydrated || add.pending}
          >
            <Plus aria-hidden />
            {t("connections.bot.add")}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-72">
          {choices.map((c) => (
            <DropdownMenuItem
              key={c.connection}
              disabled={c.unusable === "same_service"}
              onSelect={() =>
                add.send({ connection: c.connection, value: "allow" })
              }
              className="flex-col items-start gap-0"
            >
              <span>{namedAs(c, serviceOf(c))}</span>
              {c.unusable === "same_service" && (
                <span className="text-muted-foreground">
                  {t("connections.bot.sameService")}
                </span>
              )}
              {c.personOnly && (
                <span className="text-muted-foreground">
                  {t("connections.personOnly")}
                </span>
              )}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Failure state={add.state} />
    </div>
  );
}

function Answerer({
  org,
  bot,
  read,
  warn,
}: {
  org: string;
  bot: string;
  read: Ready;
  /** Set where a call would be asked and nobody answers. */
  warn: boolean;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const named = useWrite(setBotAnswerer, { org, bot });
  const [choosing, setChoosing] = useState<{ grn: string; name: string }>();
  const { answerer, settable, hasEmail } = read.answerer!;
  // Read here, not in the dialog's handler: the compiler reads what a
  // handler reads while rendering, and nobody is chosen until one is.
  const chosen = choosing?.grn;
  const choices =
    answerer && !read.members.some((m) => m.grn === answerer.id)
      ? [...read.members, { grn: answerer.id, name: answerer.name }]
      : read.members;
  const choose = (grn: string) => {
    const next = choices.find((m) => m.grn === grn);
    if (!next || grn === answerer?.id) return;
    // Only what garam says has no email skips the notice.
    if (hasEmail === false) named.send({ answerer: grn });
    else setChoosing(next);
  };
  return (
    <section
      aria-labelledby="bot-answerer-title"
      className="flex flex-col gap-2"
    >
      <h3 id="bot-answerer-title" className="font-medium">
        {t("connections.bot.asksGoTo")}
      </h3>
      {settable ? (
        <Select
          value={answerer?.id ?? ""}
          onValueChange={choose}
          disabled={!hydrated || named.pending}
        >
          <SelectTrigger aria-labelledby="bot-answerer-title" className="w-64">
            <SelectValue placeholder={t("connections.bot.nobody")}>
              {answerer?.name}
            </SelectValue>
          </SelectTrigger>
          <SelectContent position="popper">
            {choices.map((m) => (
              <SelectItem key={m.grn} value={m.grn}>
                {m.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : (
        <p>{answerer?.name ?? t("connections.bot.nobody")}</p>
      )}
      {warn && (
        <p className="text-muted-foreground">
          {t("connections.bot.unanswered")}
        </p>
      )}
      <Failure state={named.state} />
      <AlertDialog
        open={choosing !== undefined}
        onOpenChange={(open) => !open && setChoosing(undefined)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("connections.bot.asksGoTo")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("connections.bot.earlierMail", {
                name: choosing?.name ?? "",
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("shared.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => chosen && named.send({ answerer: chosen })}
            >
              {t("connections.bot.change")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
