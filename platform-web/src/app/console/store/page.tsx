import { Store } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { lookupStoreProducts } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ApiUnreachable } from "../_components/api-unreachable";
import { EmptyState } from "../_components/empty-state";
import { PageHeader } from "../_components/page-header";

/** Head metadata for the Store, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("store.pageTitle") };
}

type Props = { searchParams: Promise<{ q?: string | string[] }> };

/**
 * The Store's shop window (mockup 9): every published product as a
 * card with its cover, title, short intro and maker, narrowed by a
 * search. A card opens the product's page.
 */
export default async function StorePage({ searchParams }: Props) {
  const { q } = await searchParams;
  const query = typeof q === "string" ? q : "";
  const t = translator(await readLocale());
  const products = await lookupStoreProducts(query);

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("store.title")} />
      <form role="search" className="flex gap-2">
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
      {products.status !== "ok" ? (
        <ApiUnreachable subject={t("store.title")} />
      ) : products.data.length === 0 ? (
        <EmptyState icon={Store} title={t("store.empty")} />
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
                </div>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
