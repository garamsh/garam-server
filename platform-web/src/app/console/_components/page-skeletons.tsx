"use client";

import { useTranslator } from "@/lib/messages/locale-context";
import {
  chatColumn,
  chatFace,
  chatFoot,
  chatHead,
} from "@garam/design/chat/shape.ts";
import { Skeleton } from "@garam/design/ui/skeleton";

const LIST_ROWS = [0, 1, 2, 3, 4];

/**
 * A skeleton fades in after 300 ms rather than at once: a page read
 * quickly is drawn without a flash of grey in between, and one read
 * slowly shows its shape before it settles. The menu row that was
 * pressed is marked selected from the press (`IntentLink`).
 */
const APPEAR =
  "flex flex-col gap-6 animate-in fade-in fill-mode-both delay-300 duration-300";
const DETAIL_FACTS = [0, 1, 2, 3];

/**
 * The shape a list page takes while its data is in flight: the header
 * and a table's rows, as `ListPage` and the table primitive draw them —
 * no card and no filter bar, which a list has only once it asks for one.
 */
export function ListPageSkeleton() {
  const t = useTranslator();
  return (
    <div role="status" aria-label={t("console.loading")} className={APPEAR}>
      <div className="flex items-start justify-between gap-4">
        <Skeleton className="h-8 w-40" />
        <Skeleton className="h-8 w-28" />
      </div>
      <div className="flex flex-col">
        <div className="flex h-row items-center gap-4 border-b px-2">
          <Skeleton className="h-3 w-20" />
          <Skeleton className="ml-[30%] h-3 w-16" />
        </div>
        {LIST_ROWS.map((row) => (
          <div
            key={row}
            className="flex h-row items-center gap-4 border-b px-2 last:border-b-0"
          >
            <Skeleton className="h-3.5 w-1/4" />
            <Skeleton className="ml-[5%] h-3.5 w-1/6" />
          </div>
        ))}
      </div>
    </div>
  );
}

/**
 * The shape a detail page takes while its object is being read: the
 * object header, the tab row and the facts, as `DetailPage` draws them.
 */
export function DetailPageSkeleton() {
  const t = useTranslator();
  return (
    <div role="status" aria-label={t("console.loading")} className={APPEAR}>
      <div className="flex flex-col gap-2">
        <Skeleton className="h-6 w-56" />
        <Skeleton className="h-5 w-32" />
      </div>
      <div className="flex gap-4 border-b pb-2">
        <Skeleton className="h-5 w-16" />
        <Skeleton className="h-5 w-16" />
        <Skeleton className="h-5 w-16" />
      </div>
      <div className="flex flex-col">
        {DETAIL_FACTS.map((fact) => (
          <div key={fact} className="flex gap-6 border-b py-3 last:border-b-0">
            <Skeleton className="h-4 w-28" />
            <Skeleton className="h-4 w-48" />
          </div>
        ))}
      </div>
    </div>
  );
}

/**
 * The shape a settings page takes while it is prepared: the header,
 * then one section's card, as `SettingsPage` draws them.
 */
export function SettingsPageSkeleton() {
  const t = useTranslator();
  return (
    <div role="status" aria-label={t("console.loading")} className={APPEAR}>
      <div className="flex flex-col gap-2">
        <Skeleton className="h-6 w-40" />
        <Skeleton className="h-4 w-72 max-w-full" />
      </div>
      <div className="grid gap-8 md:grid-cols-[11rem_1fr]">
        <Skeleton className="hidden h-5 w-24 md:block" />
        <div className="flex flex-col gap-4 rounded-xl border p-4">
          <Skeleton className="h-5 w-32" />
          <Skeleton className="h-8 w-full max-w-sm" />
          <Skeleton className="h-48 w-full" />
        </div>
      </div>
    </div>
  );
}

// The bars of a page's lines, as wide as writing tends to run.
const PAGE_LINES = ["w-full", "w-11/12", "w-4/5", "w-full", "w-2/3"];

/**
 * The shape of a Cowork page: its header line, its title and its lines,
 * on the shared page's own measures. Shown at once, since it stands for
 * a press the person is waiting on.
 */
export function CoworkPageSkeleton() {
  const t = useTranslator();
  return (
    <div
      role="status"
      aria-label={t("console.loading")}
      className="flex min-h-full flex-col"
    >
      <div className="flex min-h-12 items-center px-4 max-md:pl-14 touch:min-h-14">
        <Skeleton className="h-3.5 w-32" />
      </div>
      <div className="mx-auto w-full max-w-[40.5rem] px-6 pt-12 pointer:pl-16">
        <Skeleton className="h-10 w-2/3" />
        <Skeleton className="mt-3 h-3.5 w-40" />
        <div className="mt-8 flex flex-col gap-4">
          {PAGE_LINES.map((width, line) => (
            <Skeleton key={line} className={`h-4 ${width}`} />
          ))}
        </div>
      </div>
    </div>
  );
}

// Who spoke, side by side as the messages stand.
const BUBBLES = ["w-1/2", "self-end w-1/3", "w-3/5", "self-end w-2/5"];

/** The shape of an open conversation: its head, messages and box. */
export function ChatThreadSkeleton() {
  const t = useTranslator();
  return (
    <div
      role="status"
      aria-label={t("console.loading")}
      className="flex h-dvh min-h-0 flex-col"
    >
      <div className={chatHead}>
        <Skeleton className={`rounded-full ${chatFace} size-9.5`} />
        <Skeleton className="h-4 w-32" />
      </div>
      <div className={`${chatColumn} min-h-0 flex-1 justify-end px-10`}>
        {BUBBLES.map((shape, row) => (
          <Skeleton key={row} className={`h-10 rounded-xl ${shape}`} />
        ))}
      </div>
      <div className={chatFoot}>
        <Skeleton className="h-24 w-full rounded-xl" />
      </div>
    </div>
  );
}
