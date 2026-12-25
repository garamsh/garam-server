"use client";

import { CoworkHome, type HomeRow } from "@garam/design/cowork/home/home.tsx";
import { FileText } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";

import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { useHomeWords } from "../_components/cowork/home-words";
import { useViewerZone } from "../_components/cowork/viewer-zone";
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
  const words = useHomeWords(t("cowork.sharedWithMe.none"));
  const router = useRouter();
  const zone = useViewerZone(timeZone);
  return (
    <CoworkHome
      title={t("shell.menu.documents")}
      lead={<OpenMenu />}
      locale={locale}
      now={new Date(now)}
      timeZone={zone}
      again={() => router.refresh()}
      words={words}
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
