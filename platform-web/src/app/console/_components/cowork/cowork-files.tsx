"use client";

import { CoworkHome, type HomeRow } from "@garam/design/cowork/home/home.tsx";
import { PaperclipIcon } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";

import { listFilePages, type WirePage } from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { OpenMenu } from "../tasks/open-menu";
import { useHomeWords } from "./home-words";
import { coworkHref } from "./links";
import { notifyFailure } from "./toasts";
import { useViewerZone } from "./viewer-zone";

// What was read on after the first answer, and the read it followed: a
// later read of the screen starts over.
interface ReadOn {
  from: string;
  pages: WirePage[];
  next: string | undefined;
}

/**
 * The organization's files, drawn by the list the desktop draws them
 * with. An answer at a time: the rest is read where it is asked for.
 */
export function OrgCoworkFiles({
  org,
  first,
  next,
  names,
  now,
  timeZone,
}: {
  org: string;
  first: WirePage[];
  /** Set while there is more to read. */
  next: string | undefined;
  /** People and bots by their GRN. */
  names: Record<string, string>;
  now: string;
  timeZone: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const words = useHomeWords(t("cowork.noFiles"));
  const router = useRouter();
  const zone = useViewerZone(timeZone);
  const [kept, setKept] = useState<ReadOn>();
  const reading = useRef(false);
  const rest = kept?.from === now ? kept : undefined;
  const token = rest ? rest.next : next;

  // A file changed between two reads is met in both; the first holds.
  const pages = new Map<string, WirePage>();
  for (const page of [...first, ...(rest?.pages ?? [])]) {
    if (!pages.has(page.id)) pages.set(page.id, page);
  }
  const rows: HomeRow[] = [...pages.values()].map((page) => ({
    id: page.id,
    icon: PaperclipIcon,
    title: page.title,
    parent: page.parentTitle,
    who: names[page.editor] ?? "",
    at: page.changedAt,
  }));

  const readOn = async (from: string) => {
    if (reading.current) return;
    reading.current = true;
    try {
      const found = await listFilePages(org, from);
      if (!found.ok) return notifyFailure(found.message);
      setKept({
        from: now,
        pages: [...(rest?.pages ?? []), ...found.value.pages],
        next: found.value.nextPageToken,
      });
    } catch (error) {
      notifyFailure(error instanceof Error ? error.message : String(error));
    } finally {
      reading.current = false;
    }
  };

  return (
    <CoworkHome
      title={t("cowork.files")}
      lead={<OpenMenu />}
      locale={locale}
      now={new Date(now)}
      timeZone={zone}
      words={words}
      rows={rows}
      // Reading the screen again would drop what was read on.
      again={rest ? undefined : () => router.refresh()}
      more={
        token === undefined
          ? undefined
          : { label: t("cowork.w.more"), run: () => void readOn(token) }
      }
      open={(id, className, children) => (
        <Link href={coworkHref(org, id)} className={className}>
          {children}
        </Link>
      )}
    />
  );
}
