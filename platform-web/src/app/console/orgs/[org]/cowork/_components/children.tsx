import Link from "next/link";

import { LocalTime } from "@/components/local-time";
import type { CoworkDrawer, CoworkNode } from "@/features/orgs";
import type { Locale } from "@/lib/locale";
import type { Translate } from "@/lib/messages";

import { TYPE_ICON, coworkHref } from "../../../../_components/cowork/types";

/** How a drawer shows what it holds (mockup 14 screens 06 and 08). */
export type CoworkView = "cards" | "table";

/**
 * The view a query names, else the drawer's own where it is one of the
 * two drawn here, else cards.
 */
export function viewOf(
  query: string | undefined,
  drawer?: CoworkDrawer,
): CoworkView {
  if (query === "cards" || query === "table") return query;
  return drawer?.view === "table" ? "table" : "cards";
}

/** Cards or Table, each a link that keeps the caller on the page. */
export function ViewToggle({
  href,
  view,
  t,
}: {
  href: string;
  view: CoworkView;
  t: Translate;
}) {
  return (
    <nav
      aria-label={t("cowork.views")}
      className="flex rounded-lg bg-muted p-1 text-sm"
    >
      {(["cards", "table"] as const).map((candidate) => (
        <Link
          key={candidate}
          href={`${href}?view=${candidate}`}
          aria-current={view === candidate ? "page" : undefined}
          className="rounded-md px-3 py-1 text-muted-foreground outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-background aria-[current=page]:font-medium aria-[current=page]:text-foreground aria-[current=page]:shadow-sm"
        >
          {t(`cowork.${candidate}`)}
        </Link>
      ))}
    </nav>
  );
}

/** A property's value as words: a list joined, a tick as Yes. */
function said(value: unknown, t: Translate): string {
  if (value === undefined || value === null || value === false) return "";
  if (value === true) return t("cowork.checked");
  if (Array.isArray(value)) return value.map((v) => said(v, t)).join(", ");
  if (typeof value === "object") return "";
  return String(value);
}

/**
 * What a drawer holds, as cards or as a table whose columns are the
 * drawer's fields between the title and when each last changed.
 */
export function Children({
  org,
  nodes,
  drawer,
  view,
  t,
  locale,
}: {
  org: string;
  nodes: readonly CoworkNode[];
  drawer?: CoworkDrawer;
  view: CoworkView;
  t: Translate;
  locale: Locale;
}) {
  if (view === "cards") {
    return (
      <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {nodes.map((node) => {
          const Icon = TYPE_ICON[node.type];
          return (
            <li key={node.id}>
              <Link
                href={coworkHref(org, node.id)}
                className="flex h-full flex-col gap-4 rounded-xl border p-4 outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                <span className="flex size-9 items-center justify-center rounded-lg bg-muted">
                  <Icon aria-hidden className="size-5" />
                </span>
                <span className="font-medium">{node.name}</span>
                <span className="sr-only">{t(`cowork.type.${node.type}`)}</span>
              </Link>
            </li>
          );
        })}
      </ul>
    );
  }
  const fields = drawer?.fields ?? [];
  return (
    <div className="overflow-x-auto rounded-xl border">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b bg-muted/50 text-left text-muted-foreground">
            <th className="px-4 py-2 font-medium">
              {t("cowork.column.title")}
            </th>
            <th className="px-4 py-2 font-medium">{t("cowork.column.type")}</th>
            {fields.map((field) => (
              <th key={field.name} className="px-4 py-2 font-medium">
                {field.name}
              </th>
            ))}
            <th className="px-4 py-2 font-medium">
              {t("cowork.column.changed")}
            </th>
          </tr>
        </thead>
        <tbody>
          {nodes.map((node) => (
            <tr key={node.id} className="border-b last:border-b-0">
              <td className="px-4 py-3">
                <Link
                  href={coworkHref(org, node.id)}
                  className="font-medium underline-offset-4 hover:underline"
                >
                  {node.name}
                </Link>
              </td>
              <td className="px-4 py-3">{t(`cowork.type.${node.type}`)}</td>
              {fields.map((field) => (
                <td key={field.name} className="px-4 py-3">
                  {said(node.properties[field.name], t)}
                </td>
              ))}
              <td className="px-4 py-3">
                <LocalTime value={node.changedAt} locale={locale} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/**
 * The way to the next page of a drawer past 200 nodes, and back to its
 * first; nothing where the drawer fits on one.
 */
export function Pages({
  href,
  view,
  next,
  after,
  t,
}: {
  href: string;
  view: CoworkView;
  next?: string;
  after?: string;
  t: Translate;
}) {
  if (!next && !after) return null;
  return (
    <p className="flex gap-4 text-sm">
      {next && (
        <Link
          href={`${href}?${new URLSearchParams({ view, after: next })}`}
          className="underline"
        >
          {t("cowork.more")}
        </Link>
      )}
      {after && (
        <Link href={`${href}?view=${view}`} className="underline">
          {t("cowork.firstPage")}
        </Link>
      )}
    </p>
  );
}
