import { Receipt } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { lookupMyOrders } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Badge } from "@garam/design/ui/badge";

import { orderStateText } from "../_components/order-state";
import { ApiUnreachable } from "../../_components/api-unreachable";
import { EmptyState } from "../../_components/empty-state";
import { PageHeader } from "../../_components/page-header";

/** Head metadata for the person's orders, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("store.pageTitle") };
}

/** The orders the person placed, in any name, newest first. */
export default async function MyOrdersPage() {
  const locale = await readLocale();
  const t = translator(locale);
  const orders = await lookupMyOrders();
  const when = (at: string) =>
    new Intl.DateTimeFormat(locale, { dateStyle: "medium" }).format(
      new Date(at),
    );

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("store.yourOrders")}
        count={orders.status === "ok" ? orders.data.length : undefined}
      />
      {orders.status !== "ok" ? (
        <ApiUnreachable subject={t("store.yourOrders")} />
      ) : orders.data.length === 0 ? (
        <EmptyState icon={Receipt} title={t("store.noOrders")} />
      ) : (
        <ul className="flex flex-col divide-y rounded-lg border">
          {orders.data.map((order) => (
            <li key={order.id}>
              <Link
                href={`/console/store/orders/${order.id}`}
                className="flex items-center justify-between gap-3 p-4 outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                <span className="flex min-w-0 flex-col">
                  <span className="truncate font-medium">{order.title}</span>
                  <span className="text-muted-foreground">
                    {when(order.placedAt)}
                  </span>
                </span>
                <Badge variant="secondary">{orderStateText(t, order)}</Badge>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
