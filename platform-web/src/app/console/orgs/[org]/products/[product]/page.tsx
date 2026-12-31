import type { Metadata } from "next";
import Link from "next/link";

import {
  lookupOrgMembers,
  lookupProductBoard,
  lookupProductOrders,
  personNames,
  storeKinds,
  type ProductBoard,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Badge } from "@garam/design/ui/badge";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { AboutForm } from "./_components/about-form";
import { AddItem } from "./_components/add-item";
import { AddProcess } from "./_components/add-process";
import { MoveItem } from "./_components/move-item";
import { fromLabel } from "./_components/order-from";

import { productsMetadata } from "../_components/title";

/** Head metadata for a product's route, in the request's language. */
export async function generateMetadata({
  params,
}: {
  params: Promise<{ org: string }>;
}): Promise<Metadata> {
  return productsMetadata((await params).org);
}

type Params = {
  params: Promise<{ org: string; product: string }>;
  searchParams: Promise<{ tab?: string }>;
};

/**
 * One product: its Work board, a column per process with the items in
 * it, and its About tab, what the Store shows. The board is read whole,
 * so a column and its items always agree.
 */
export default async function ProductPage({ params, searchParams }: Params) {
  const { org, product } = await params;
  const { tab } = await searchParams;
  const locale = await readLocale();
  const t = translator(locale);
  const [board, people, orders] = await Promise.all([
    lookupProductBoard(org, product),
    lookupOrgMembers(org),
    lookupProductOrders(org, product),
  ]);

  if (board.status === "unreachable") {
    return <ApiUnreachable subject={t("products.subject")} />;
  }
  if (board.status === "forbidden") {
    return <RefusedRead subject={t("products.subject")} />;
  }

  const members = (people.status === "ok" ? people.data : []).map((member) => ({
    grn: member.userGrn,
    label: member.nickname ?? t("people.noName"),
  }));
  const nameOf = personNames(t, people);
  const { processes, items } = board.data as ProductBoard;
  const about = tab === "about";
  const base = `/console/orgs/${org}/products/${product}`;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={board.data.product.name} />
      <nav aria-label={t("products.tabs")} className="flex gap-4">
        <Link
          href={base}
          scroll={false}
          aria-current={about ? undefined : "page"}
          className={about ? "text-muted-foreground" : "font-medium"}
        >
          {t("products.tab.work")}
        </Link>
        <Link
          href={`${base}?tab=orders`}
          scroll={false}
          aria-current={tab === "orders" ? "page" : undefined}
          className={tab === "orders" ? "font-medium" : "text-muted-foreground"}
        >
          {t("products.tab.orders")}
          {orders.status === "ok" && orders.data.length > 0
            ? ` ${orders.data.length}`
            : ""}
        </Link>
        <Link
          href={`${base}?tab=about`}
          scroll={false}
          aria-current={about ? "page" : undefined}
          className={about ? "font-medium" : "text-muted-foreground"}
        >
          {t("products.tab.about")}
        </Link>
      </nav>
      {tab === "orders" ? (
        orders.status === "unreachable" ? (
          <ApiUnreachable subject={t("products.subject")} />
        ) : orders.status === "forbidden" ? (
          <RefusedRead subject={t("products.subject")} />
        ) : orders.data.length === 0 ? (
          <p className="text-muted-foreground">{t("products.orders.empty")}</p>
        ) : (
          <ul className="flex flex-col gap-3">
            {orders.data.map((order) => (
              <li
                key={order.id}
                className="flex flex-col gap-1 rounded-md border p-3"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium wrap-anywhere">
                    {order.title}
                  </span>
                  <Badge variant="secondary">
                    {t(`products.orders.state.${order.state}`)}
                  </Badge>
                  <span className="text-muted-foreground">
                    {fromLabel(t, order.for, order.forSubject, people)}
                  </span>
                  <span className="text-muted-foreground">
                    {new Intl.DateTimeFormat(locale, {
                      dateStyle: "medium",
                    }).format(new Date(order.placedAt))}
                  </span>
                  <Link
                    href={`${base}/orders/${encodeURIComponent(order.id)}`}
                    className="ml-auto"
                  >
                    {t("products.orders.open")}
                  </Link>
                </div>
                {order.request && (
                  <p className="wrap-anywhere">
                    <span className="text-muted-foreground">
                      {t("products.orders.request")}:{" "}
                    </span>
                    {order.request}
                  </p>
                )}
                {order.result && (
                  <p className="wrap-anywhere">
                    <span className="text-muted-foreground">
                      {t("products.orders.result")}:{" "}
                    </span>
                    {order.result}
                  </p>
                )}
              </li>
            ))}
          </ul>
        )
      ) : about ? (
        <AboutForm
          org={org}
          product={product}
          promotion={board.data.product.promotion}
          published={board.data.product.published}
          kinds={storeKinds}
        />
      ) : (
        <>
          {processes.length === 0 && (
            <p className="text-muted-foreground">{t("products.noProcess")}</p>
          )}
          <div className="flex gap-4 overflow-x-auto">
            {processes.map((process) => (
              <section
                key={process.id}
                aria-label={process.name}
                className="flex w-64 shrink-0 flex-col gap-2 rounded-md border p-3"
              >
                <header className="flex items-center justify-between gap-2">
                  <h2 className="font-medium wrap-anywhere">{process.name}</h2>
                  <AddItem org={org} process={process.id} locale={locale} />
                </header>
                <p className="text-muted-foreground">{nameOf(process.owner)}</p>
                <ul className="flex flex-col gap-2">
                  {items
                    .filter((item) => item.process === process.id)
                    .map((item) => (
                      <li
                        key={item.id}
                        className="flex flex-col gap-2 rounded-md border p-2"
                      >
                        <span className="wrap-anywhere">{item.title}</span>
                        <Badge variant="secondary" className="self-start">
                          {t(`products.state.${item.state}`)}
                        </Badge>
                        {item.state === "open" && (
                          <MoveItem
                            org={org}
                            item={item.id}
                            onward={process.next.map((id) => ({
                              id,
                              name:
                                processes.find((p) => p.id === id)?.name ?? id,
                            }))}
                          />
                        )}
                      </li>
                    ))}
                </ul>
              </section>
            ))}
          </div>
          <div>
            <AddProcess
              org={org}
              product={product}
              locale={locale}
              members={members}
              processes={processes.map((p) => ({ id: p.id, name: p.name }))}
            />
          </div>
        </>
      )}
    </div>
  );
}
