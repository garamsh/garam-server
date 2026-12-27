"use client";

import {
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type ColumnDefTemplate,
  type RowData,
  type RowSelectionState,
  type SortingState,
} from "@tanstack/react-table";
import { ArrowDown, ArrowUp, ChevronsUpDown, Search } from "lucide-react";
import { useState } from "react";

import { useTranslator } from "@/lib/messages/locale-context";
import { cn } from "@garam/design/lib/class-names";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@garam/design/ui/table";

export type { ColumnDef } from "@tanstack/react-table";

declare module "@tanstack/react-table" {
  // The generics are the interface's own, so they cannot be left out.
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  interface ColumnMeta<TData extends RowData, TValue> {
    /** Classes of the column's header and cells, as a breakpoint hides it. */
    className?: string;
  }
}

/** Fewer rows than this are read at a glance, so no search is offered. */
export const SEARCH_FROM = 6;

const ARIA_SORT = { asc: "ascending", desc: "descending" } as const;

/**
 * The selection without the rows `data` no longer holds, the same object
 * where none was gone. Row ids are the position where `getRowId` is not
 * given, which a changed list does not keep, so nothing is dropped then.
 */
function withoutGone<TData>(
  chosen: RowSelectionState,
  data: TData[],
  getRowId: ((row: TData) => string) | undefined,
): RowSelectionState {
  if (getRowId === undefined) return chosen;
  const held = new Set(data.map(getRowId));
  const ids = Object.keys(chosen);
  if (ids.every((id) => held.has(id))) return chosen;
  return Object.fromEntries(
    ids.filter((id) => held.has(id)).map((id) => [id, true]),
  );
}

/**
 * A cell drawn by calling its function, not by mounting it as a
 * component as `flexRender` does: a page declares its columns as it
 * renders, so the functions are new each time, and a new component type
 * remounts the cell and closes what it had open. A cell function
 * therefore uses no hooks.
 */
function content<Props extends object>(
  cell: ColumnDefTemplate<Props> | undefined,
  props: Props,
): React.ReactNode {
  return typeof cell === "function" ? cell(props) : cell;
}

/**
 * A list of objects as a table: sortable by the columns that allow it,
 * searchable when `search` is given and the list holds more than a
 * screenful's glance (`SEARCH_FROM` rows), and paged past `pageSize`
 * rows.
 * `empty` is what stands in for a list with nothing in it; a list the
 * caller was refused is not empty and is the page's to say, so it never
 * reaches here as `[]`.
 *
 * `filters` are the page's own controls, in one row with the search; they
 * stay where the list they narrow is empty.
 *
 * With `selection`, each row carries a checkbox named by
 * `selection.name`, and once a row is chosen `selection.actions` renders
 * above the table, for acting on several at once.
 *
 * Column definitions carry functions, so they are declared in a client
 * module next to the page that uses them.
 */
export function DataTable<TData>({
  label,
  columns,
  data,
  getRowId,
  empty,
  search,
  filters,
  pageSize = 25,
  density = "default",
  selection,
  isOpen,
}: {
  /** What the table lists, as its accessible caption. */
  label: string;
  columns: ColumnDef<TData, unknown>[];
  data: TData[];
  getRowId?: (row: TData) => string;
  empty: React.ReactNode;
  /** Offers a search over every column's text. */
  search?: { placeholder: string };
  filters?: React.ReactNode;
  pageSize?: number;
  density?: "default" | "compact";
  selection?: {
    /** How a row's checkbox is named: "Select scout". */
    name: (row: TData) => string;
    /** Whether a row may be chosen; a row it refuses has no checkbox. */
    enabled?: (row: TData) => boolean;
    actions: (selected: TData[], clear: () => void) => React.ReactNode;
  };
  /** Marks the row whose own panel is open, by one shade. */
  isOpen?: (row: TData) => boolean;
}) {
  const t = useTranslator();
  const [sorting, setSorting] = useState<SortingState>([]);
  const [query, setQuery] = useState("");
  const [chosen, setRowSelection] = useState<RowSelectionState>({});
  // A row chosen and then gone from the data is chosen no more, so it
  // is not chosen again if it comes back.
  const rowSelection = withoutGone(chosen, data, getRowId);
  if (rowSelection !== chosen) setRowSelection(rowSelection);
  // TanStack Table hands back one mutable instance whose methods read
  // fresh state, so the React Compiler leaves this component unmemoized
  // — which is what it needs, and nothing below is memoized either.
  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data,
    columns,
    getRowId,
    state: { sorting, globalFilter: query, rowSelection },
    enableRowSelection: selection
      ? (row) => selection.enabled?.(row.original) ?? true
      : false,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onGlobalFilterChange: setQuery,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    initialState: { pagination: { pageSize } },
  });

  if (data.length === 0) {
    if (!filters) return <>{empty}</>;
    return (
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
          {filters}
        </div>
        {empty}
      </div>
    );
  }

  const rows = table.getRowModel().rows;
  const matched = table.getFilteredRowModel().rows.length;
  const { pageIndex } = table.getState().pagination;
  const first = pageIndex * pageSize + 1;
  const last = Math.min(first + pageSize - 1, matched);
  // What the toolbar acts on is what the table lists now: a row the
  // search hides is not acted on unseen.
  const selected = table
    .getFilteredSelectedRowModel()
    .rows.map((row) => row.original);
  const span = columns.length + (selection ? 1 : 0);
  const searching = search !== undefined && data.length >= SEARCH_FROM;

  return (
    <div className="flex flex-col gap-3">
      {(searching || filters) && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
          {searching && (
            <div className="relative w-full max-w-xs">
              <Search
                aria-hidden
                className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
              />
              <Input
                type="search"
                value={query}
                onChange={(event) => {
                  setQuery(event.target.value);
                  table.setPageIndex(0);
                }}
                placeholder={search.placeholder}
                aria-label={search.placeholder}
                className="pl-8"
              />
            </div>
          )}
          {filters}
        </div>
      )}
      {selection && (
        // Kept mounted so the count is announced, out of the layout
        // until a row is chosen.
        <div
          className={
            selected.length > 0
              ? "flex min-h-8 flex-wrap items-center gap-2"
              : "sr-only"
          }
        >
          <span
            className="text-muted-foreground tabular-nums"
            aria-live="polite"
          >
            {selected.length > 0 &&
              t("shared.selected", { count: selected.length })}
          </span>
          {selected.length > 0 &&
            selection.actions(selected, () => setRowSelection({}))}
        </div>
      )}
      <div>
        <Table data-density={density}>
          <caption className="sr-only">{label}</caption>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id} className="hover:bg-transparent">
                {selection && (
                  <TableHead className="w-10 px-3">
                    <input
                      type="checkbox"
                      aria-label={t("shared.selectAll")}
                      checked={table.getIsAllPageRowsSelected()}
                      ref={(input) => {
                        if (input) {
                          input.indeterminate =
                            table.getIsSomePageRowsSelected();
                        }
                      }}
                      onChange={table.getToggleAllPageRowsSelectedHandler()}
                      className="size-4 align-middle accent-primary"
                    />
                  </TableHead>
                )}
                {group.headers.map((header) => {
                  const sorted = header.column.getIsSorted();
                  return (
                    <TableHead
                      key={header.id}
                      aria-sort={sorted ? ARIA_SORT[sorted] : undefined}
                      className={cn(
                        "h-10 px-3 text-xs font-medium text-muted-foreground",
                        header.column.columnDef.meta?.className,
                      )}
                    >
                      {header.isPlaceholder ? null : header.column.getCanSort() ? (
                        <button
                          type="button"
                          onClick={header.column.getToggleSortingHandler()}
                          className="-mx-1 inline-flex items-center gap-1 rounded-md px-1 py-0.5 outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
                        >
                          {flexRender(
                            header.column.columnDef.header,
                            header.getContext(),
                          )}
                          {sorted === "asc" ? (
                            <ArrowUp aria-hidden className="size-3.5" />
                          ) : sorted === "desc" ? (
                            <ArrowDown aria-hidden className="size-3.5" />
                          ) : (
                            <ChevronsUpDown
                              aria-hidden
                              className="size-3.5 opacity-50"
                            />
                          )}
                        </button>
                      ) : (
                        flexRender(
                          header.column.columnDef.header,
                          header.getContext(),
                        )
                      )}
                    </TableHead>
                  );
                })}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {rows.length === 0 ? (
              <TableRow className="hover:bg-transparent">
                <TableCell
                  colSpan={span}
                  className="h-24 text-center text-muted-foreground"
                >
                  {t("shared.noMatch", { query })}
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => (
                <TableRow
                  key={row.id}
                  data-state={row.getIsSelected() ? "selected" : undefined}
                  data-open={isOpen?.(row.original) ? "" : undefined}
                  className="data-open:bg-muted"
                >
                  {selection && (
                    <TableCell className="w-10 px-3">
                      {row.getCanSelect() && (
                        <input
                          type="checkbox"
                          aria-label={selection.name(row.original)}
                          checked={row.getIsSelected()}
                          onChange={row.getToggleSelectedHandler()}
                          className="size-4 align-middle accent-primary"
                        />
                      )}
                    </TableCell>
                  )}
                  {row.getVisibleCells().map((cell) => (
                    <TableCell
                      key={cell.id}
                      className={cn(
                        "h-12 px-3",
                        cell.column.columnDef.meta?.className,
                      )}
                    >
                      {content(cell.column.columnDef.cell, cell.getContext())}
                    </TableCell>
                  ))}
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
      {matched > pageSize && (
        <nav
          aria-label={t("shared.pages", { label })}
          className="flex items-center justify-between gap-3 text-muted-foreground"
        >
          <span aria-live="polite">
            {t("shared.range", { first, last, total: matched })}
          </span>
          <div className="flex gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => table.previousPage()}
              disabled={!table.getCanPreviousPage()}
            >
              {t("shared.previous")}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => table.nextPage()}
              disabled={!table.getCanNextPage()}
            >
              {t("shared.next")}
            </Button>
          </div>
        </nav>
      )}
    </div>
  );
}
