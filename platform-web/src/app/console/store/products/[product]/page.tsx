import { Store } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { lookupOrderingNames, lookupStoreProduct } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { PageHeader } from "../../../_components/page-header";
import { OrderForm } from "../../_components/order-form";

/** Head metadata for a product of the Store, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("store.pageTitle") };
}

type Params = { params: Promise<{ product: string }> };

/**
 * One product of the Store (mockup 9): its cover, who makes it and its
 * introduction, beside the order form with the names it may be placed
 * in.
 */
export default async function StoreProductPage({ params }: Params) {
  const { product: id } = await params;
  const t = translator(await readLocale());
  const [product, ordering] = await Promise.all([
    lookupStoreProduct(id),
    lookupOrderingNames(),
  ]);
  if (product.status !== "ok") {
    return <ApiUnreachable subject={t("store.title")} />;
  }
  const shown = product.data;
  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={shown.title}
        description={t("store.by", { org: shown.orgName })}
      />
      <Link href="/console/store" className="text-muted-foreground">
        {t("store.back")}
      </Link>
      <div className="grid gap-8 lg:grid-cols-[minmax(0,1fr)_22rem]">
        <div className="flex flex-col gap-4">
          {shown.hasImage ? (
            // eslint-disable-next-line @next/next/no-img-element -- the cover sits behind the session, so the image optimizer cannot fetch it.
            <img
              src={`/console/store/cover/${shown.id}`}
              alt=""
              className="aspect-video w-full rounded-lg object-cover"
            />
          ) : (
            <div
              aria-hidden
              className="flex aspect-video w-full items-center justify-center rounded-lg bg-muted text-muted-foreground"
            >
              <Store className="size-10" />
            </div>
          )}
          <p className="text-muted-foreground">{shown.summary}</p>
          <p className="wrap-anywhere whitespace-pre-wrap">
            {shown.introduction}
          </p>
        </div>
        <OrderForm
          product={shown.id}
          names={ordering.names}
          namesFailed={ordering.failed}
        />
      </div>
    </div>
  );
}
