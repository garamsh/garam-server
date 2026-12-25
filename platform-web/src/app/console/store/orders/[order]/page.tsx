import type { Metadata } from "next";
import Link from "next/link";

import { lookupMyOrder, slugFromGrn } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Badge } from "@garam/design/ui/badge";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { PageHeader } from "../../../_components/page-header";
import {
  AskChanges,
  SayInOrder,
  WithdrawOrder,
} from "../../_components/order-actions";
import { OrderFiles } from "../../_components/order-files";
import { orderStateText } from "../../_components/order-state";

/** Head metadata for one order of the person, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("store.pageTitle") };
}

type Params = { params: Promise<{ order: string }> };

/**
 * One order of the person (mockup 9): the steps its work has taken,
 * the conversation with the maker, what was delivered, and what the
 * orderer may still do: ask for changes, write, or withdraw. Nobody
 * answers for a deleted maker, so there it is only to withdraw.
 */
export default async function MyOrderPage({ params }: Params) {
  const { order: id } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const detail = await lookupMyOrder(id);
  if (detail.status !== "ok") {
    return <ApiUnreachable subject={t("store.yourOrders")} />;
  }
  const { order, steps, messages, files } = detail.data;
  const attachments = files.filter((file) => file.role === "attachment");
  const results = files.filter((file) => file.role === "result");
  const when = (at: string) =>
    new Intl.DateTimeFormat(locale, {
      dateStyle: "medium",
      timeStyle: "short",
    }).format(new Date(at));
  const maker = order.maker;
  const name =
    order.for === "me"
      ? t("store.order.for.me")
      : t(`store.order.for.${order.for}`, {
          name: slugFromGrn(order.forSubject ?? ""),
        });

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={order.title} description={order.productName} />
      <Link href="/console/store/orders" className="text-muted-foreground">
        {t("store.yourOrders")}
      </Link>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary">{orderStateText(t, order)}</Badge>
        <span className="text-muted-foreground">{name}</span>
        <span className="text-muted-foreground">{when(order.placedAt)}</span>
      </div>
      {order.makerDeleted && (
        <p className="text-muted-foreground">{t("store.order.makerDeleted")}</p>
      )}
      {order.request && (
        <section className="flex flex-col gap-1">
          <h2 className="font-medium">{t("store.order.request")}</h2>
          <p className="wrap-anywhere whitespace-pre-wrap">{order.request}</p>
        </section>
      )}
      {attachments.length > 0 && (
        <section className="flex flex-col gap-1">
          <h2 className="font-medium">{t("store.order.attachments")}</h2>
          <OrderFiles
            base={`/console/store/orders/${order.id}/files`}
            files={attachments}
          />
        </section>
      )}
      <section className="flex flex-col gap-1">
        <h2 className="font-medium">{t("store.order.steps")}</h2>
        <ol className="flex flex-col gap-1">
          <li>
            {t("store.order.sent")}{" "}
            <span className="text-muted-foreground">
              {when(order.placedAt)}
            </span>
          </li>
          {steps.map((step) => (
            <li key={`${step.process}-${step.at}`}>
              {step.process}{" "}
              <span className="text-muted-foreground">{when(step.at)}</span>
            </li>
          ))}
          {order.deliveredAt && (
            <li>
              {t("store.order.deliveredStep")}{" "}
              <span className="text-muted-foreground">
                {when(order.deliveredAt)}
              </span>
            </li>
          )}
        </ol>
      </section>
      <section className="flex flex-col gap-1">
        <h2 className="font-medium">{t("store.order.results")}</h2>
        {order.result ? (
          <p className="wrap-anywhere whitespace-pre-wrap">{order.result}</p>
        ) : (
          results.length === 0 && (
            <p className="text-muted-foreground">{t("store.order.noResult")}</p>
          )
        )}
        {results.length > 0 && (
          <>
            <h3 className="text-muted-foreground">{t("store.order.files")}</h3>
            <OrderFiles
              base={`/console/store/orders/${order.id}/files`}
              files={results}
            />
          </>
        )}
      </section>
      <section className="flex flex-col gap-2">
        <h2 className="font-medium">{t("store.order.talk", { maker })}</h2>
        {messages.length === 0 ? (
          <p className="text-muted-foreground">{t("store.order.noMessages")}</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {messages.map((message) => (
              <li key={message.id} className="rounded-md border p-3">
                <div className="text-muted-foreground">
                  {message.side === "orderer"
                    ? t("store.order.you.said")
                    : maker}{" "}
                  · {when(message.at)}
                  {message.kind === "change" && ` · ${t("store.order.change")}`}
                </div>
                <p className="wrap-anywhere whitespace-pre-wrap">
                  {message.body}
                </p>
              </li>
            ))}
          </ul>
        )}
      </section>
      {order.state !== "withdrawn" && (
        <div className="flex flex-wrap gap-2">
          {!order.makerDeleted && <SayInOrder order={order.id} maker={maker} />}
          {order.state === "delivered" && !order.makerDeleted && (
            <AskChanges order={order.id} />
          )}
          {order.state === "open" && <WithdrawOrder order={order.id} />}
        </div>
      )}
    </div>
  );
}
