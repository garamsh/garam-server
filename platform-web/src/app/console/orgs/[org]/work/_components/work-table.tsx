"use client";

import Link from "next/link";
import { useState, useTransition } from "react";

import { Button } from "@garam/design/ui/button";
import { MemberMark } from "@/components/member-mark";
import { Time } from "@/components/time";
import { useTranslator } from "@/lib/messages/locale-context";

import { readMoreWork } from "./read-more-work";
import type { WorkRow } from "./work-rows";

/** A bot's face and name, leading to its page. */
export function BotCell({ bot }: { bot: WorkRow["bot"] }) {
  return (
    <span data-console-name="">
      <MemberMark
        kind="agent"
        grn={bot.grn}
        name={bot.name}
        look={bot.look}
        size={20}
      />
      <Link href={bot.href} className="truncate">
        {bot.name}
      </Link>
    </span>
  );
}

/**
 * Tasks of the organization's bots: those that wait for a person, or with
 * `bot` the ones it finished. A row the server named no task of says that
 * it is not shared, and no more (garam ADR-0490).
 */
export function WorkTable({
  org,
  bot = null,
  rows,
  next,
  label,
}: {
  org: string;
  /** The bot whose page this is, which the rows then do not name. */
  bot?: string | null;
  rows: WorkRow[];
  next?: string;
  label: string;
}) {
  const t = useTranslator();
  const [more, setMore] = useState<{
    rows: WorkRow[];
    next?: string;
    failed?: boolean;
  }>({ rows: [], next });
  const [reading, start] = useTransition();
  const readMore = (from: string) =>
    start(async () => {
      const read = await readMoreWork(org, bot, from);
      setMore((held) =>
        read.status === "ok"
          ? { rows: [...held.rows, ...read.rows], next: read.next }
          : { ...held, failed: true },
      );
    });
  return (
    <div data-console-panel="">
      <table data-console-table="" aria-label={label}>
        <colgroup>
          {bot === null && <col className="w-[34%] md:w-[22%]" />}
          <col />
          <col data-wide-only="" className="md:w-[40%]" />
          <col className="w-28 md:w-[16%]" />
        </colgroup>
        <thead>
          <tr>
            {bot === null && <th>{t("orgBots.work.bot")}</th>}
            <th>{t("orgBots.work.task")}</th>
            <th data-wide-only="">
              {t(bot === null ? "orgBots.work.asks" : "orgBots.work.result")}
            </th>
            <th>
              {t(bot === null ? "orgBots.work.since" : "orgBots.work.when")}
            </th>
          </tr>
        </thead>
        <tbody>
          {[...rows, ...more.rows].map((row, index) => (
            <tr key={index}>
              {bot === null && (
                <td>
                  <BotCell bot={row.bot} />
                </td>
              )}
              {row.task === undefined ? (
                <td data-muted="">{t("orgBots.work.notShared")}</td>
              ) : row.task.unreadable ? (
                <td data-muted="">{t("orgBots.work.unreadable")}</td>
              ) : (
                <td title={row.task.title}>{row.task.title}</td>
              )}
              <td data-wide-only="" data-muted="" title={row.task?.said}>
                {row.task?.said}
              </td>
              <td data-muted="">
                <Time value={row.at} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {more.next !== undefined && (
        <div className="flex items-center gap-3 border-t px-3.5 py-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={reading}
            onClick={() => readMore(more.next as string)}
          >
            {t("orgBots.work.more")}
          </Button>
          {more.failed && !reading && (
            <p role="alert" className="text-danger">
              {t("orgBots.work.moreFailed")}
            </p>
          )}
        </div>
      )}
    </div>
  );
}
