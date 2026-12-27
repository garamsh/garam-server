"use client";

import { CoworkHome, type HomeRow } from "@garam/design/cowork/home/home.tsx";
import { useUnsaved } from "@garam/design/cowork/page/use-page.ts";
import { useRouter } from "next/navigation";

import type { WirePage } from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { openPalette } from "../command-palette";
import { OpenMenu } from "../tasks/open-menu";
import { coworkHref, TYPE_ICON } from "./links";
import { useHomeWords } from "./home-words";
import { useNewPage } from "./new-page";
import { usePort } from "./ports";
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
  const port = usePort(shell?.people.find((p) => p.you)?.id ?? "", org);
  const unsaved = useUnsaved(port);
  // A page with unsaved writing need not be among those that changed last.
  const titles = new Map(
    [...(shell?.tree ?? []), ...pages].map((page) => [page.id, page.title]),
  );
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
      unsaved={{
        title: t("cowork.unsaved"),
        discard: t("cowork.unsaved.discard"),
        // A page the reader's tree no longer holds is not named; its
        // writing goes after its seven days.
        rows: unsaved.pages.flatMap(({ page }) => {
          const title = titles.get(page);
          return title === undefined ? [] : [{ id: page, title }];
        }),
        drop: (id) => void unsaved.discard(id),
      }}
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
