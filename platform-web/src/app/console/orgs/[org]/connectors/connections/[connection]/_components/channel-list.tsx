"use client";

import { Hash, Lock, Plus, X } from "lucide-react";
import { useId } from "react";

import {
  SettingsList,
  SettingsRow,
  SettingsTile,
} from "@garam/design/settings/frame.tsx";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";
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
import type { SlackChannel } from "@/features/orgs";
import {
  giveSlackChannel,
  setSlackChannelUnnamed,
  takeSlackChannel,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { slugFromGrn } from "@/lib/grn";
import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import {
  useWrite,
  WriteFailure,
} from "../../../../../../_components/use-write";

/** A bot that has Slack and that the reader may configure, by GRN. */
export type GivenBot = { id: string; name: string };

type ChannelBot = SlackChannel["bots"][number];

// Why a channel cannot be changed, and why a bot is not called in one.
// garam may name more of either than this console knows.
const CLOSED: Record<string, MessageKey> = {
  shared: "slackChannels.shared",
  left: "slackChannels.left",
  no_answer: "slackChannels.noAnswer",
};
const UNUSABLE: Record<string, MessageKey> = {
  off: "slackChannels.off",
  not_given: "slackChannels.notGiven",
  owner_not_in_it: "slackChannels.ownerNotIn",
};

// What the choice of nobody is as a value, which a select needs.
const NOBODY = "nobody";

/**
 * The channels garam's Slack app was invited to, with the bots that can
 * be called in each and the one that answers a call that names none
 * (garam ADR-0485 decisions 6, 7 and 15).
 */
export function ChannelList({
  org,
  channels,
  given,
}: {
  org: string;
  channels: SlackChannel[];
  given: GivenBot[];
}) {
  const t = useTranslator();
  return (
    <SettingsList label={t("slackChannels.title")}>
      {channels.map((channel) => (
        <li key={channel.id}>
          <ChannelRow org={org} channel={channel} given={given} />
        </li>
      ))}
    </SettingsList>
  );
}

function ChannelRow({
  org,
  channel,
  given,
}: {
  org: string;
  channel: SlackChannel;
  given: GivenBot[];
}) {
  const t = useTranslator();
  const { bots, mayGive, whyNot, unnamed } = channel;
  const named = channel.channel.name;
  const name = named === undefined ? t("slackChannels.private") : `#${named}`;
  // Of a private channel the reader is not in, its name says it all.
  const closed =
    !mayGive && whyNot !== "not_in_it"
      ? t(CLOSED[whyNot ?? ""] ?? "slackChannels.closed")
      : undefined;
  return (
    <SettingsRow
      leading={
        <SettingsTile>
          {channel.channel.private ? <Lock /> : <Hash />}
        </SettingsTile>
      }
      title={
        <span className="wrap-anywhere">
          {name}
          {named !== undefined && channel.channel.private && (
            <span className="sr-only"> ({t("slackChannels.private")})</span>
          )}
        </span>
      }
      detail={
        <>
          {closed && <p>{closed}</p>}
          {(bots.length > 0 || mayGive) && (
            <dl className="flex flex-col">
              <Fact name={t("slackChannels.bots")}>
                {bots.length === 0
                  ? t("slackChannels.none")
                  : bots.map(({ bot }) => bot.name).join(", ")}
              </Fact>
              {bots.length > 0 && (
                <Fact name={t("slackChannels.unnamed")}>
                  {bots.find(({ bot }) => bot.id === unnamed)?.bot.name ??
                    t("slackChannels.none")}
                </Fact>
              )}
            </dl>
          )}
        </>
      }
      wrap
    >
      {mayGive && (
        <EditDialog org={org} channel={channel} name={name} given={given} />
      )}
    </SettingsRow>
  );
}

function Fact({ name, children }: { name: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-wrap gap-x-1.5">
      <dt>{name}:</dt>
      <dd className="min-w-0 text-foreground wrap-anywhere">{children}</dd>
    </div>
  );
}

/** What a channel's bots are changed in; each choice is sent as it is made. */
function EditDialog({
  org,
  channel,
  name,
  given,
}: {
  org: string;
  channel: SlackChannel;
  name: string;
  given: GivenBot[];
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const botsId = useId();
  const { bots } = channel;
  const fields = { org, channel: channel.id };
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button
          variant="outline"
          size="sm"
          disabled={!hydrated}
          aria-label={t("slackChannels.editNamed", { name })}
        >
          {t("slackChannels.edit")}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="wrap-anywhere">{name}</DialogTitle>
          <DialogDescription>{t("slackChannels.readers")}</DialogDescription>
        </DialogHeader>
        <section aria-labelledby={botsId} className="flex flex-col gap-2">
          <h3 id={botsId} className="font-medium">
            {t("slackChannels.bots")}
          </h3>
          {bots.length > 0 ? (
            <ul
              aria-labelledby={botsId}
              className="flex flex-col divide-y rounded-md border"
            >
              {bots.map((one) => (
                <BotRow key={one.bot.id} fields={fields} of={one} />
              ))}
            </ul>
          ) : (
            <p className="text-muted-foreground">{t("slackChannels.none")}</p>
          )}
          <AddBot
            fields={fields}
            choices={given.filter(
              ({ id }) => !bots.some(({ bot }) => bot.id === id),
            )}
          />
        </section>
        {bots.length > 0 && <Unnamed fields={fields} channel={channel} />}
        <DialogFooter>
          <DialogClose asChild>
            <Button>{t("slackChannels.done")}</Button>
          </DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

type Fields = { org: string; channel: string };

function BotRow({
  fields,
  of: { bot, mayChange, unusable },
}: {
  fields: Fields;
  of: ChannelBot;
}) {
  const t = useTranslator();
  const take = useWrite(takeSlackChannel, {
    ...fields,
    bot: slugFromGrn(bot.id),
  });
  return (
    <li className="flex min-h-12 items-center gap-3 px-3 py-2">
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="wrap-anywhere">{bot.name}</span>
        {unusable !== undefined && (
          <span className="text-muted-foreground">
            {t(UNUSABLE[unusable] ?? "slackChannels.unusable")}
          </span>
        )}
        <WriteFailure state={take.state} />
      </div>
      {mayChange && (
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("slackChannels.removeNamed", { name: bot.name })}
          disabled={take.pending}
          onClick={() => take.send()}
        >
          <X aria-hidden />
        </Button>
      )}
    </li>
  );
}

function AddBot({ fields, choices }: { fields: Fields; choices: GivenBot[] }) {
  const t = useTranslator();
  const add = useWrite(giveSlackChannel, fields);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {choices.length === 0 ? (
        <p className="text-muted-foreground">{t("slackChannels.addNone")}</p>
      ) : (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" disabled={add.pending}>
              <Plus aria-hidden />
              {t("slackChannels.add")}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-64">
            {choices.map(({ id, name }) => (
              <DropdownMenuItem
                key={id}
                onSelect={() => add.send({ bot: slugFromGrn(id) })}
              >
                {name}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      <WriteFailure state={add.state} />
    </div>
  );
}

/**
 * Who answers a call that names no bot. One bot alone is that one,
 * whatever was picked, and one the reader may not configure is neither
 * picked nor put out of its place.
 */
function Unnamed({
  fields,
  channel: { bots, unnamed },
}: {
  fields: Fields;
  channel: SlackChannel;
}) {
  const t = useTranslator();
  const id = useId();
  const pick = useWrite(setSlackChannelUnnamed, fields);
  const picked = bots.find(({ bot }) => bot.id === unnamed);
  const label = t("slackChannels.unnamed");
  return (
    <section aria-labelledby={id} className="flex flex-col gap-2">
      <h3 id={id} className="font-medium">
        {label}
      </h3>
      {bots.length === 1 || picked?.mayChange === false ? (
        <p>{picked?.bot.name ?? t("slackChannels.none")}</p>
      ) : (
        <Select
          value={picked?.bot.id ?? NOBODY}
          onValueChange={(next) =>
            pick.send({ bot: next === NOBODY ? "" : next })
          }
          disabled={pick.pending}
        >
          <SelectTrigger aria-labelledby={id} className="w-64 max-w-full">
            <SelectValue>
              {picked?.bot.name ?? t("slackChannels.none")}
            </SelectValue>
          </SelectTrigger>
          <SelectContent position="popper">
            <SelectItem value={NOBODY}>{t("slackChannels.none")}</SelectItem>
            {bots
              .filter(({ mayChange }) => mayChange)
              .map(({ bot }) => (
                <SelectItem key={bot.id} value={bot.id}>
                  {bot.name}
                </SelectItem>
              ))}
          </SelectContent>
        </Select>
      )}
      <WriteFailure state={pick.state} />
    </section>
  );
}
