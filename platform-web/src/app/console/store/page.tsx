import { Store } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import {
  lookupStoreProducts,
  storeKinds,
  type StoreKind,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { cn } from "@garam/design/lib/class-names";
import { Input } from "@garam/design/ui/input";

import { ApiUnreachable } from "../_components/api-unreachable";
import { EmptyState } from "../_components/empty-state";
import { PageHeader } from "../_components/page-header";
import { durationText } from "./_components/duration";

/** Head metadata for the Store, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("store.pageTitle") };
}

type Props = {
  searchParams: Promise<{ q?: string | string[]; kind?: string | string[] }>;
};

/** The kind a query names, none for anything else. */
function kindOf(value: string | string[] | undefined): StoreKind | undefined {
  return storeKinds.find((kind) => kind === value);
}

/**
 * The Store's shop window (mockup 9): every published product as a
 * card with its cover, title, short intro and maker, narrowed by a
 * search. A card opens the product's page.
 */
export default async function StorePage({ searchParams }: Props) {
  const { q, kind: kindParam } = await searchParams;
  const query = typeof q === "string" ? q : "";
  const kind = kindOf(kindParam);
  const t = translator(await readLocale());
  const products = await lookupStoreProducts(query, kind);
  const kindHref = (next: StoreKind | undefined) => {
    const params = new URLSearchParams();
    if (query !== "") params.set("q", query);
    if (next !== undefined) params.set("kind", next);
    return params.size === 0
      ? "/console/store"
      : `/console/store?${params.toString()}`;
  };

  // A Store with nothing in it at all offers nothing to search or
  // narrow; one that a query or a kind emptied keeps both.
  const bare =
    products.status === "ok" &&
    products.data.length === 0 &&
    query === "" &&
    kind === undefined;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("store.title")} />
      {!bare && (
        <>
          <form role="search" className="flex gap-2">
            {kind !== undefined && (
              <input type="hidden" name="kind" value={kind} />
            )}
            <Input
              name="q"
              type="search"
              defaultValue={query}
              aria-label={t("store.searchLabel")}
              placeholder={t("store.searchLabel")}
              autoComplete="off"
            />
            <Button type="submit" variant="outline">
              {t("store.search")}
            </Button>
          </form>
          <nav
            aria-label={t("store.kindLabel")}
            className="flex flex-wrap gap-2"
          >
            {[undefined, ...storeKinds].map((choice) => (
              <Link
                key={choice ?? "all"}
                href={kindHref(choice)}
                // The kind chosen, not the page: the menu marks the page.
                aria-current={choice === kind ? "true" : undefined}
                className={cn(
                  "inline-flex h-8 items-center rounded-full border px-3 text-sm",
                  choice === kind
                    ? "border-primary bg-primary text-primary-foreground"
                    : "bg-background hover:bg-accent",
                )}
              >
                {t(`store.kind.${choice ?? "all"}`)}
              </Link>
            ))}
          </nav>
        </>
      )}
      {products.status !== "ok" ? (
        <ApiUnreachable subject={t("store.title")} />
      ) : products.data.length === 0 ? (
        <EmptyState
          icon={Store}
          title={bare ? t("store.none") : t("store.empty")}
        />
      ) : (
        <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {products.data.map((product) => (
            <li key={product.id} className="overflow-hidden rounded-lg border">
              <Link
                href={`/console/store/products/${product.id}`}
                className="flex h-full flex-col outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                {product.hasImage ? (
                  // eslint-disable-next-line @next/next/no-img-element -- the cover sits behind the session, so the image optimizer cannot fetch it.
                  <img
                    src={`/console/store/cover/${product.id}`}
                    alt=""
                    className="aspect-video w-full object-cover"
                  />
                ) : (
                  <div
                    aria-hidden
                    className="flex aspect-video w-full items-center justify-center bg-muted text-muted-foreground"
                  >
                    <Store className="size-8" />
                  </div>
                )}
                <div className="flex flex-col gap-1 p-4">
                  <span className="font-medium">{product.title}</span>
                  <span className="text-muted-foreground">
                    {product.summary}
                  </span>
                  <span className="text-muted-foreground">
                    {t("store.by", { org: product.orgName })}
                  </span>
                  {product.durationHours > 0 && (
                    <span className="text-muted-foreground">
                      {durationText(t, product.durationHours)}
                    </span>
                  )}
                </div>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
