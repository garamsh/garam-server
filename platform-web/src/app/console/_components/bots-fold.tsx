"use client";

import { ListChecks } from "lucide-react";
import { usePathname, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";

import { MemberMark } from "@/components/member-mark";
import { StatusDot } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "./intent-link";
import { orgHref, parseConsolePath } from "./navigation";
import { shellBots, type ShellBot } from "./read-shell-bots";
import { SIDEBAR_ROW } from "./sidebar-row";

/**
 * The bots under Bots: the whole list, then each bot with its face and
 * its state, opening its profile. They are read when the entry is
 * unfolded, not for every page of the organization, and again on each
 * page inside it. Where the read fails, only the list's row stays.
 */
export function BotsFold({ org, label }: { org: string; label: string }) {
  const t = useTranslator();
  const path = usePathname();
  const location = parseConsolePath(path);
  const item = location.kind === "org" ? location.item : undefined;
  const open = useSearchParams().get("bot") ?? item;
  const [read, setRead] = useState<{ org: string; bots: ShellBot[] } | null>(
    null,
  );
  useEffect(() => {
    let current = true;
    shellBots(org).then(
      (bots) => {
        if (current && bots) setRead({ org, bots });
      },
      () => {},
    );
    return () => {
      current = false;
    };
  }, [org, path]);
  const bots = read?.org === org ? read.bots : null;

  return (
    <ul aria-label={label} className="flex flex-col">
      <li>
        <IntentLink
          href={orgHref(org, "agents")}
          aria-current={open === undefined ? "page" : undefined}
          className={SIDEBAR_ROW}
        >
          <ListChecks aria-hidden className="size-4 shrink-0" />
          <span className="flex-1 truncate">{t("shell.bots.all")}</span>
          {bots && (
            <span className="text-caption font-normal text-muted-foreground tabular-nums">
              {bots.length}
            </span>
          )}
        </IntentLink>
      </li>
      {bots?.map((bot) => (
        <li key={bot.identifier}>
          <IntentLink
            href={`${orgHref(org, "agents")}?bot=${bot.identifier}`}
            aria-current={open === bot.identifier ? "page" : undefined}
            className={SIDEBAR_ROW}
          >
            <MemberMark kind="agent" name={bot.name} size={22} />
            <span className="min-w-0 flex-1 truncate">{bot.name}</span>
            <StatusDot tone={bot.tone} label={bot.state} compact />
          </IntentLink>
        </li>
      ))}
    </ul>
  );
}
