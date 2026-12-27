"use client";

import {
  ChevronDownIcon,
  ChevronRightIcon,
  ChevronUpIcon,
  SearchIcon,
} from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { SETTINGS_FIELD } from "@garam/design/settings/frame.tsx";
import { cn } from "@garam/design/lib/class-names";
import { Input } from "@garam/design/ui/input";
import { useTranslator } from "@/lib/messages/locale-context";

/** One project as the tab lists it, counted on the server. */
export type ProjectRow = {
  id: string;
  name: string;
  href: string;
  /** Absent where a list behind the row could not be read. */
  held?: {
    /** Absent where a name could not be read. */
    names?: readonly string[];
    people: number;
    bots: number;
  };
};

/**
 * The organization's projects, looked through by name and ordered by
 * it, each row opening the project's own page.
 */
export function ProjectList({ rows }: { rows: readonly ProjectRow[] }) {
  const t = useTranslator();
  const [query, setQuery] = useState("");
  const [ascending, setAscending] = useState(true);
  const word = query.trim().toLocaleLowerCase();
  const shown = rows
    .filter((row) => row.name.toLocaleLowerCase().includes(word))
    .sort((a, b) => a.name.localeCompare(b.name) * (ascending ? 1 : -1));
  const Arrow = ascending ? ChevronUpIcon : ChevronDownIcon;

  return (
    <div className="-mt-2 flex flex-col gap-3">
      <div className="relative">
        <SearchIcon
          aria-hidden
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
        />
        <Input
          type="search"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          aria-label={t("projects.search")}
          placeholder={t("projects.search")}
          className={cn("pl-9", SETTINGS_FIELD)}
        />
      </div>
      {shown.length === 0 ? (
        <p className="text-muted-foreground">{t("projects.noMatch")}</p>
      ) : (
        <table className="w-full table-fixed border-b text-sm">
          <thead className="text-muted-foreground">
            <tr className="h-10 border-b">
              <th
                aria-sort={ascending ? "ascending" : "descending"}
                className="text-left font-normal"
              >
                <button
                  type="button"
                  onClick={() => setAscending(!ascending)}
                  className="flex h-10 cursor-pointer items-center gap-1 outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {t("projects.col.name")}
                  <Arrow aria-hidden className="size-3.5" />
                </button>
              </th>
              <th className="w-2/5 px-3 text-left font-normal max-md:hidden">
                {t("projects.col.members")}
              </th>
              <th className="w-20 px-3 text-left font-normal">
                {t("projects.col.people")}
              </th>
              <th className="w-20 px-3 text-left font-normal">
                {t("projects.col.bots")}
              </th>
              <th className="w-8" />
            </tr>
          </thead>
          <tbody>
            {shown.map((row) => (
              <tr key={row.id} className="relative h-11 border-b">
                <td className="truncate pr-3">
                  <Link
                    href={row.href}
                    className="outline-none after:absolute after:inset-0 focus-visible:underline"
                  >
                    {row.name}
                  </Link>
                </td>
                {row.held ? (
                  <>
                    <td className="truncate px-3 text-muted-foreground max-md:hidden">
                      {row.held.names === undefined
                        ? t("projects.unread")
                        : row.held.names.join(", ") || t("projects.none")}
                    </td>
                    <td className="px-3 text-muted-foreground">
                      {row.held.people === 0
                        ? t("projects.none")
                        : t("projects.people", {
                            count: String(row.held.people),
                          })}
                    </td>
                    <td className="px-3 text-muted-foreground">
                      {row.held.bots === 0
                        ? t("projects.none")
                        : t("projects.bots", { count: String(row.held.bots) })}
                    </td>
                  </>
                ) : (
                  <td colSpan={3} className="px-3 text-muted-foreground">
                    {t("projects.unread")}
                  </td>
                )}
                <td>
                  <ChevronRightIcon
                    aria-hidden
                    className="size-4 text-muted-foreground"
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}
