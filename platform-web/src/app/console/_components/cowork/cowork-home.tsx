"use client";

import { CoworkHome, type HomeRow } from "@garam/design/cowork/home/home.tsx";
import { useRouter } from "next/navigation";

import type { WirePage } from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { openPalette } from "../command-palette";
import { OpenMenu } from "../tasks/open-menu";
import { coworkHref, TYPE_ICON } from "./links";
import { useHomeWords } from "./home-words";
import { useNewPage } from "./new-page";
import { useShellCowork } from "./report";
import { useViewerZone } from "./viewer-zone";
import { IntentLink } from "../intent-link";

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
  partial,
}: {
  org: string;
  pages: WirePage[];
  /** The list stopped before all that may be read was looked at. */
  partial: boolean;
  /** People and bots by their GRN. */
  names: Record<string, string>;
  now: string;
  timeZone: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const words = useHomeWords(t("cowork.empty"));
  const router = useRouter();
  const shell = useShellCowork();
  const create = useNewPage(org, shell, (href) => router.push(href));
  const zone = useViewerZone(timeZone);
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
      timeZone={zone}
      words={words}
      rows={rows}
      again={() => router.refresh()}
      more={
        partial ? { label: t("cowork.home.find"), run: openPalette } : undefined
      }
      create={
        shell?.mayWrite
          ? { label: t("cowork.w.newPage"), run: () => void create() }
          : undefined
      }
      open={(id, className, children) => (
        <IntentLink href={coworkHref(org, id)} className={className}>
          {children}
        </IntentLink>
      )}
    />
  );
}
