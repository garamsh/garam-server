"use client";

import {
  CoworkHome,
  type AgendaRow,
  type HomeRow,
} from "@garam/design/cowork/home/home.tsx";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { createCoworkPort, type WirePage } from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { OpenMenu } from "../tasks/open-menu";
import { coworkHref, TYPE_ICON } from "./links";
import { notify } from "./toasts";

/**
 * The organization's Cowork home, drawn by the screen the desktop draws
 * (ADR-0416): the reader's schedules and to-dos, then the pages that
 * changed last.
 */
export function OrgCoworkHome({
  org,
  pages,
  schedule,
  todos,
  names,
  after,
  mayWrite,
  now,
  timeZone,
}: {
  org: string;
  pages: WirePage[];
  schedule: AgendaRow[];
  todos: AgendaRow[];
  /** People and bots by their GRN. */
  names: Record<string, string>;
  /** The last page at the top, which a new one follows. */
  after?: string;
  mayWrite: boolean;
  now: string;
  timeZone: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const router = useRouter();
  const [making, setMaking] = useState(false);
  const port = useMemo(
    () => createCoworkPort(org, { timeZone }),
    [org, timeZone],
  );
  const rows: HomeRow[] = pages.map((page) => ({
    id: page.id,
    icon: TYPE_ICON[page.kind],
    title: page.title,
    parent: page.parentTitle,
    who: names[page.editor] ?? "",
    at: page.changedAt,
  }));
  const newPage = async () => {
    setMaking(true);
    try {
      const made = await port.createPage(null, after);
      router.push(coworkHref(org, made.id));
    } catch (error) {
      notify(error instanceof Error ? error.message : String(error));
      setMaking(false);
    }
  };
  return (
    <CoworkHome
      title={t("cowork.title")}
      lead={<OpenMenu />}
      locale={locale}
      now={new Date(now)}
      timeZone={timeZone}
      words={{
        newPage: t("cowork.w.newPage"),
        empty: t("cowork.empty"),
        untitled: t("cowork.w.untitled"),
        justNow: t("cowork.w.justNow"),
        mySchedule: t("cowork.home.mySchedule"),
        myTodos: t("cowork.home.myTodos"),
        reading: t("cowork.home.reading"),
      }}
      rows={rows}
      schedule={schedule}
      todos={todos}
      open={(id, className, children) => (
        <Link href={coworkHref(org, id)} className={className}>
          {children}
        </Link>
      )}
      newPage={mayWrite ? newPage : undefined}
      making={making}
    />
  );
}
