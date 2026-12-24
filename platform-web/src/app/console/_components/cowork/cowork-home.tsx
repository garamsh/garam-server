"use client";

import { CoworkHome, type HomeRow } from "@garam/design/cowork/home/home.tsx";
import Link from "next/link";

import type { WirePage } from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { OpenMenu } from "../tasks/open-menu";
import { coworkHref, TYPE_ICON } from "./links";
import { useHomeWords } from "./home-words";

/**
 * The organization's Cowork home, drawn by the screen the desktop draws
 * (ADR-0416): the pages that changed last.
 */
export function OrgCoworkHome({
  org,
  pages,
  names,
  now,
  timeZone,
}: {
  org: string;
  pages: WirePage[];
  /** People and bots by their GRN. */
  names: Record<string, string>;
  now: string;
  timeZone: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const words = useHomeWords(t("cowork.empty"));
  const rows: HomeRow[] = pages.map((page) => ({
    id: page.id,
    icon: TYPE_ICON[page.kind],
    title: page.title,
    parent: page.parentTitle,
    who: names[page.editor] ?? "",
    at: page.changedAt,
  }));
  return (
    <CoworkHome
      title={t("cowork.recent")}
      lead={<OpenMenu />}
      locale={locale}
      now={new Date(now)}
      timeZone={timeZone}
      words={words}
      rows={rows}
      open={(id, className, children) => (
        <Link href={coworkHref(org, id)} className={className}>
          {children}
        </Link>
      )}
    />
  );
}
