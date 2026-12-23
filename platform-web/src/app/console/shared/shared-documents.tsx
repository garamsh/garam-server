"use client";

import { CoworkHome, type HomeRow } from "@garam/design/cowork/home/home.tsx";
import { FileText } from "lucide-react";
import Link from "next/link";

import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { OpenMenu } from "../_components/tasks/open-menu";

/**
 * The pages shared with the reader, drawn as the desktop draws a person's
 * documents (ADR-0416).
 */
export function SharedDocuments({
  rows,
  now,
  timeZone,
}: {
  rows: (Omit<HomeRow, "icon" | "id"> & { share: string })[];
  now: string;
  timeZone: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  return (
    <CoworkHome
      title={t("shell.menu.documents")}
      lead={<OpenMenu />}
      locale={locale}
      now={new Date(now)}
      timeZone={timeZone}
      words={{
        newPage: t("cowork.w.newPage"),
        empty: t("cowork.sharedWithMe.none"),
        untitled: t("cowork.w.untitled"),
        justNow: t("cowork.w.justNow"),
        mySchedule: t("cowork.home.mySchedule"),
        myTodos: t("cowork.home.myTodos"),
        reading: t("cowork.home.reading"),
      }}
      rows={rows.map((row) => ({ ...row, id: row.share, icon: FileText }))}
      open={(share, className, children) => (
        <Link
          href={`/console/documents/${encodeURIComponent(share)}`}
          className={className}
        >
          {children}
        </Link>
      )}
    />
  );
}
