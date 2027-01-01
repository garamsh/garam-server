"use client";

import { useState, useTransition } from "react";
import { usePathname, useRouter } from "next/navigation";

import { Avatar, AvatarFallback } from "@garam/design/ui/avatar";
import { Button } from "@garam/design/ui/button";
import { cn } from "@garam/design/lib/class-names";
import { personInitials } from "@garam/design/lib/person-initials";
import type { AccessLogQuery } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";
import { orElse } from "@/lib/unsent-action";

import { FilterBar, type Choice } from "./filter-bar";
import { addressOf, narrowed, type Filters } from "./filters";
import { readOlder } from "./read-older";
import type { Row } from "./rows";

export type Notices = readonly string[];

/** What reading further back answered. */
export type Older =
  | { status: "ok"; rows: Row[]; next?: string; notices: Notices }
  | { status: "failed"; failure: string }
  | { status: "stale" };

export type Lines = {
  rows: readonly Row[];
  next?: string;
  notices: Notices;
};

/**
 * The organization's access log: one list, newest first, narrowed by
 * filters the address keeps.
 */
export function AccessLog({
  org,
  filters,
  query,
  people,
  peopleUnread,
  automatic,
  gone,
  failure,
  lines,
}: {
  org: string;
  filters: Filters;
  /** What garam was asked, which the pages after ask again. */
  query: AccessLogQuery;
  people: readonly Choice[];
  peopleUnread: boolean;
  /** How many lines nobody caused. */
  automatic?: number;
  /** Said at the end of a list that reaches past what is kept. */
  gone?: string;
  failure?: string;
  /** Absent where the log was not read. */
  lines?: Lines;
}) {
  const t = useTranslator();
  const router = useRouter();
  const pathname = usePathname();
  const [reading, start] = useTransition();

  function show(next: Filters) {
    const search = addressOf(next);
    start(() =>
      router.replace(search ? `${pathname}?${search}` : pathname, {
        scroll: false,
      }),
    );
  }

  return (
    <div data-console-panel="" aria-busy={reading}>
      <FilterBar
        filters={filters}
        people={people}
        peopleUnread={peopleUnread}
        show={show}
        automatic={
          automatic || filters.automatic ? (automatic ?? 0) : undefined
        }
      />
      {failure ? (
        <p role="alert" className="px-3.5 py-3 text-danger">
          {failure}
        </p>
      ) : (
        lines && (
          // A list read again starts over from what was read.
          <List
            key={`${addressOf(filters)} ${lines.next}`}
            org={org}
            query={query}
            first={lines}
            empty={t(
              narrowed(filters) ? "accessLog.noMatch" : "accessLog.empty",
            )}
            gone={gone}
          />
        )
      )}
    </div>
  );
}

function List({
  org,
  query,
  first,
  empty,
  gone,
}: {
  org: string;
  query: AccessLogQuery;
  first: Lines;
  empty: string;
  gone?: string;
}) {
  const t = useTranslator();
  const router = useRouter();
  const [older, setOlder] = useState<Row[]>([]);
  const [next, setNext] = useState(first.next);
  const [notices, setNotices] = useState(first.notices);
  const [failure, setFailure] = useState<string>();
  const [busy, start] = useTransition();
  const rows = [...first.rows, ...older];
  const undone = rows.some((row) => row.undone);

  function more(token: string) {
    start(async () => {
      const page = await orElse(readOlder(org, query, token), null);
      // Left as it stands, for the reader to ask again.
      if (!page) return;
      if (page.status === "stale") {
        router.refresh();
        return;
      }
      if (page.status === "failed") {
        setFailure(page.failure);
        return;
      }
      setFailure(undefined);
      setOlder((held) => [...held, ...page.rows]);
      setNext(page.next);
      setNotices((held) => [...new Set([...held, ...page.notices])]);
    });
  }

  return (
    <>
      {notices.map((notice) => (
        <p
          key={notice}
          role="status"
          className="border-b border-(--console-line) px-3.5 py-2 text-[13px] text-muted-foreground"
        >
          {notice}
        </p>
      ))}
      {rows.length === 0 ? (
        <p className="px-3.5 py-3 text-muted-foreground">{empty}</p>
      ) : (
        <>
          <table
            data-console-table=""
            aria-label={t("accessLog.title")}
            className="max-md:!hidden"
          >
            <colgroup>
              <col className="w-[15%] max-xl:w-38" />
              <col className="w-[25%] max-xl:w-[19%]" />
              <col className="w-[24%] max-xl:w-[26%]" />
              <col />
              <col className="w-[13%] max-xl:w-28" />
              {undone && <col className="w-24 max-xl:w-20" />}
            </colgroup>
            <thead>
              <tr>
                <th>{t("accessLog.time")}</th>
                <th>{t("accessLog.user")}</th>
                <th>{t("accessLog.event")}</th>
                <th>{t("accessLog.item")}</th>
                <th>{t("accessLog.result")}</th>
                {undone && (
                  <th>
                    <span className="sr-only">{t("accessLog.undone")}</span>
                  </th>
                )}
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.id}>
                  <td data-muted="">
                    <time dateTime={row.at}>{row.when}</time>
                  </td>
                  <td title={row.whose && `${row.who}, ${row.whose}`}>
                    <Who row={row} narrow />
                  </td>
                  <td title={row.event}>{row.event}</td>
                  <td title={[row.item, row.call].filter(Boolean).join(", ")}>
                    {row.item}
                    {row.call && (
                      <span className="block truncate text-[13px] text-muted-foreground">
                        {row.call}
                      </span>
                    )}
                  </td>
                  <td className={cn(row.denied && "text-danger")}>
                    {row.result}
                  </td>
                  {undone && (
                    <td data-muted="" className="text-right">
                      {row.undone && t("accessLog.undone")}
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
          {/* A phone has no width for columns: each line is a block. */}
          <ul className="md:hidden">
            {rows.map((row) => (
              <li
                key={row.id}
                className="border-b border-(--console-line) px-3 py-2.5 last:border-b-0"
              >
                <div className="flex items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <Who row={row} />
                  </div>
                  <time
                    dateTime={row.at}
                    className="shrink-0 text-[13px] text-muted-foreground"
                  >
                    {row.brief}
                  </time>
                </div>
                <p className="mt-1 break-words text-muted-foreground">
                  {row.event}, {row.item}
                  {(row.denied || row.undone) && ", "}
                  {row.denied && (
                    <span className="text-danger">{row.refusal}</span>
                  )}
                  {row.undone && <span>{t("accessLog.undone")}</span>}
                </p>
                {row.call && (
                  <p className="break-words text-[13px] text-muted-foreground">
                    {row.call}
                  </p>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      {failure && (
        <p role="alert" className="px-3.5 py-2 text-danger">
          {failure}
        </p>
      )}
      {next ? (
        <div className="flex justify-center border-t border-(--console-line) py-1.5">
          <Button
            type="button"
            variant="link"
            disabled={busy}
            onClick={() => more(next)}
          >
            {t("accessLog.older")}
          </Button>
        </div>
      ) : (
        gone && (
          <p className="border-t border-(--console-line) px-3.5 py-2.5 text-[13px] text-muted-foreground">
            {gone}
          </p>
        )
      )}
    </>
  );
}

// A narrow table keeps the name and leaves whose bot it is to the title.
function Who({ row, narrow = false }: { row: Row; narrow?: boolean }) {
  return (
    <span data-console-name="">
      <Avatar
        aria-hidden
        className={cn("size-6", row.bot && "rounded-md after:rounded-md")}
      >
        <AvatarFallback
          className={cn("text-[11px] font-normal", row.bot && "rounded-md")}
        >
          {personInitials(row.who)}
        </AvatarFallback>
      </Avatar>
      <span className="truncate">{row.who}</span>
      {row.whose && (
        <span
          data-muted=""
          className={cn(
            "min-w-0 shrink-[8] truncate",
            narrow && "max-xl:hidden",
          )}
        >
          {row.whose}
        </span>
      )}
    </span>
  );
}
