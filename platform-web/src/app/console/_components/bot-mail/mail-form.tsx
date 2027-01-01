"use client";

import { Check } from "lucide-react";
import Link from "next/link";
import { startTransition, useActionState, useId, useState } from "react";

import { Banner } from "@garam/design/components/banner";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import type { BotEmail } from "@/features/orgs";
import {
  setBotEmail,
  type BotEmailProblem,
  type BotEmailState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { MessageKey, Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { Answerer } from "../bot-connectors/answerer";
import { orgHref } from "../navigation";
import { SettingsSwitch } from "../settings/frame";
import { MailHead } from "./mail-head";
import { aloneText, partiesOf } from "./parties";
import type { MailChoices, MailDomain } from "./read";
import { Readers } from "./readers";

const idle: BotEmailState = { status: "idle" };

// A call nobody answered says nothing of the version it was sent with.
async function save(
  state: BotEmailState,
  formData: FormData,
): Promise<BotEmailState> {
  const sent = Number(formData.get("version"));
  const next: BotEmailState = await refuseUnsent(setBotEmail)(state, formData);
  return { ...next, version: next.version ?? sent };
}

// The problems said under the address, where the person mends them.
const OF_ADDRESS = new Set<BotEmailProblem | undefined>([
  "name",
  "nameReserved",
  "nameUsed",
  "addressNeeded",
  "domain",
]);

/** What a refused save says, in this form's words where it has them. */
function problemText(
  state: BotEmailState,
  held: string | undefined,
  t: Translate,
): string | undefined {
  if (state.status !== "error") return undefined;
  if (state.problem === undefined) return state.message;
  // garam refuses another address the same way while the bot's own can
  // still come back.
  if (state.problem === "nameUsed" && held !== undefined) {
    return t("botMail.problem.keepsAddress", { address: held });
  }
  return t(`botMail.problem.${state.problem}` satisfies MessageKey);
}

/**
 * The address the bot has now: its own at a domain that is connected, or
 * the last it had, whose domain is not.
 */
function addressOf(mail: BotEmail, domains: MailDomain[]) {
  const own = (mail.addresses ?? []).filter(
    (one) => one.kind === undefined || one.kind === "own",
  );
  const works = own.find((one) =>
    domains.some((domain) => one.address.endsWith(`@${domain.name}`)),
  );
  return { works: works?.address, held: own.at(-1)?.address };
}

/**
 * Turns a bot's mail on or off and sets how it is used, in one save of
 * all of it, which garam refuses where the settings changed since they
 * were read. It submits by hand, so a refused save keeps what was
 * chosen.
 */
export function MailForm({
  org,
  bot,
  mail,
  choices,
  answererShown,
}: {
  org: string;
  bot: string;
  mail: BotEmail;
  choices: MailChoices;
  answererShown: boolean;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const readersTitle = useId();
  const [state, submit, pending] = useActionState(save, idle);
  const [on, setOn] = useState(mail.on);
  // What was chosen stands on the settings as they were first read, and
  // not on those a later read of the page brings.
  const [readVersion] = useState(mail.version ?? 0);
  const version = state.version ?? readVersion;
  const [value, setValue] = useState<"allow" | "ask">(
    mail.value === undefined || mail.value === "allow" ? "allow" : "ask",
  );
  const [readers, setReaders] = useState(() => partiesOf(mail.readers, t));
  const { domains, connects, people, teams, unread, answerer } = choices;
  const { works, held } = addressOf(mail, domains);
  const responsible = partiesOf(mail.responsible && [mail.responsible], t)[0];
  const closed = !mail.on && !mail.available;
  const problem = state.status === "error" ? state.problem : undefined;
  const failure = pending ? undefined : problemText(state, held, t);
  const choosing = on && works === undefined && domains.length > 0;
  const ofAddress = choosing && OF_ADDRESS.has(problem);
  return (
    <>
      <MailHead>
        <SettingsSwitch
          label={t("botMail.title")}
          checked={on}
          disabled={!hydrated || pending || closed}
          onChange={setOn}
        />
      </MailHead>
      {closed && <NoDomain org={org} connects={connects} />}
      {(on || mail.on || state.status !== "idle") && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            const data = new FormData(event.currentTarget);
            startTransition(() => submit(data));
          }}
          className="flex flex-col gap-4"
        >
          <input type="hidden" name="org" value={org} />
          <input type="hidden" name="bot" value={bot} />
          <input type="hidden" name="on" value={String(on)} />
          <input type="hidden" name="value" value={value} />
          <input type="hidden" name="version" value={version} />
          {readers.map((one) => (
            <input key={one.grn} type="hidden" name="reader" value={one.grn} />
          ))}
          {on ? (
            <>
              {works === undefined ? (
                <div className="flex flex-col gap-2">
                  {held !== undefined && (
                    <p className="text-muted-foreground">
                      {t("botMail.addressDown", { address: held })}
                    </p>
                  )}
                  {choosing && (
                    <AddressFields
                      domains={domains}
                      error={ofAddress ? failure : undefined}
                      needed={held === undefined}
                    />
                  )}
                </div>
              ) : (
                <div className="flex flex-col gap-1">
                  <span className="font-medium">{t("botMail.address")}</span>
                  <span className="wrap-anywhere">{works}</span>
                </div>
              )}
              <FormField
                label={t("botMail.sending")}
                hint={t("botMail.alwaysAsks")}
              >
                {(control) => (
                  <Select
                    value={value}
                    onValueChange={(next) =>
                      setValue(next === "ask" ? "ask" : "allow")
                    }
                    disabled={!hydrated}
                  >
                    <SelectTrigger {...control} className="w-64 max-w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent position="popper">
                      {(["allow", "ask"] as const).map((each) => (
                        <SelectItem key={each} value={each}>
                          {t(`connections.bot.${each}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              </FormField>
              {answerer !== null && !answererShown && (
                <Answerer
                  org={org}
                  bot={bot}
                  answerer={answerer}
                  members={people}
                />
              )}
              {responsible === undefined ? (
                <p>
                  {t(
                    answerer?.settable
                      ? "botMail.nobody"
                      : "botMail.nobodyReads",
                  )}
                </p>
              ) : (
                <p className="text-muted-foreground">
                  {t("botMail.asked", { name: responsible.name })}
                </p>
              )}
              <div className="flex flex-col gap-2">
                <span id={readersTitle} className="font-medium">
                  {t("botMail.readers")}
                </span>
                <Readers
                  labelledBy={readersTitle}
                  readers={readers}
                  people={people.filter((one) => one.grn !== responsible?.grn)}
                  teams={teams}
                  empty={aloneText(responsible?.name, t)}
                  onChange={setReaders}
                />
                {unread && <p role="alert">{t("botMail.choicesUnread")}</p>}
              </div>
            </>
          ) : (
            <p className="text-muted-foreground">{t("botMail.whenOff")}</p>
          )}
          {problem === "changed" && !pending && (
            <div role="alert" className="flex flex-col items-start gap-2">
              <Banner tone="warn" title={t("botMail.problem.changed")} />
              <Button
                type="button"
                variant="outline"
                onClick={() => window.location.reload()}
              >
                {t("orgBots.editReload")}
              </Button>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button type="submit" disabled={!hydrated || pending}>
              {pending ? t("orgBots.editSaving") : t("orgBots.editSave")}
            </Button>
            {failure && problem !== "changed" && !ofAddress && (
              <span role="alert" className="text-destructive">
                {failure}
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
      )}
    </>
  );
}

/** Why mail cannot be turned on, and what the person can do about it. */
function NoDomain({
  org,
  connects,
}: {
  org: string;
  connects: boolean | null;
}) {
  const t = useTranslator();
  return connects ? (
    <p className="flex flex-wrap items-center gap-x-2 text-muted-foreground">
      {t("botMail.noDomain")}
      <Link
        href={`${orgHref(org, "connectors")}#mail-domains`}
        className="rounded-sm text-foreground underline underline-offset-4 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        {t("botMail.openConnectors")}
      </Link>
    </p>
  ) : (
    <p className="text-muted-foreground">{t("botMail.askAdmin")}</p>
  );
}

/** A name and the connected domain it is at. */
function AddressFields({
  domains,
  error,
  needed,
}: {
  domains: MailDomain[];
  error?: string;
  /** Set where the bot has no address, so a save takes one. */
  needed: boolean;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [domain, setDomain] = useState(domains[0]!.id);
  return (
    <FormField
      label={t("botMail.name")}
      hint={t("botMail.nameHint")}
      error={error}
    >
      {(control) => (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            {...control}
            name="name"
            required={needed}
            maxLength={40}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            className="w-44"
          />
          <span aria-hidden>@</span>
          <input type="hidden" name="domain" value={domain} />
          <Select value={domain} onValueChange={setDomain} disabled={!hydrated}>
            <SelectTrigger
              aria-label={t("botMail.domain")}
              className="w-64 max-w-full"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper">
              {domains.map((one) => (
                <SelectItem key={one.id} value={one.id}>
                  {one.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
    </FormField>
  );
}
