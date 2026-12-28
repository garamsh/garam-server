import type { Metadata } from "next";
import Link from "next/link";

import {
  lookupOrgMembers,
  lookupProductBoard,
  lookupProductOrder,
  personNames,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Badge } from "@garam/design/ui/badge";

import { ApiUnreachable } from "../../../../../../_components/api-unreachable";
import { PageHeader } from "../../../../../../_components/page-header";
import { RefusedRead } from "../../../../../../_components/refused-read";
import { fromLabel, ordererName } from "../../_components/order-from";
import { ResultFiles } from "../../_components/result-files";
import { SayToOrderer } from "../../_components/say-to-orderer";

import { productsMetadata } from "../../../_components/title";

/** Head metadata for a received order's route, in the request's language. */
export async function generateMetadata({
  params,
}: {
  params: Promise<{ org: string }>;
}): Promise<Metadata> {
  return productsMetadata((await params).org);
}

type Params = {
  params: Promise<{ org: string; product: string; order: string }>;
};

/**
 * One order a product received: what was asked, where the work is, what
 * was delivered, and the conversation with the orderer, to which the
 * maker writes.
 */
export default async function ProductOrderPage({ params }: Params) {
  const { org, product, order: id } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [detail, board, people] = await Promise.all([
    lookupProductOrder(org, id),
    lookupProductBoard(org, product),
    lookupOrgMembers(org),
  ]);
  if (detail.status === "unreachable") {
    return <ApiUnreachable subject={t("products.subject")} />;
  }
  if (detail.status === "forbidden") {
    return <RefusedRead subject={t("products.subject")} />;
  }
  const { order, steps, messages, files } = detail.data;
  const nameOf = personNames(t, people);
  const processes = board.status === "ok" ? board.data.processes : [];
  const processName = (process: string) =>
    processes.find((candidate) => candidate.id === process)?.name ?? process;
  const when = (at: string) =>
    new Intl.DateTimeFormat(locale, {
      dateStyle: "medium",
      timeStyle: "short",
    }).format(new Date(at));

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={order.title} />
      <Link
        href={`/console/orgs/${org}/products/${product}?tab=orders`}
        className="text-muted-foreground"
      >
        {t("products.orders.back")}
      </Link>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary">
          {t(`products.orders.state.${order.state}`)}
        </Badge>
        {order.state === "open" && order.turn !== "none" && (
          <Badge variant="outline">
            {t(`products.orders.turn.${order.turn}`)}
          </Badge>
        )}
        <span className="text-muted-foreground">
          {fromLabel(t, order.for, order.forSubject, people)}
        </span>
        <span className="text-muted-foreground">
          {t("products.orders.placed")} {when(order.placedAt)}
        </span>
        {order.deliveredAt && (
          <span className="text-muted-foreground">
            {t("products.orders.delivered")} {when(order.deliveredAt)}
          </span>
        )}
      </div>
      {order.request && (
        <section className="flex flex-col gap-1">
          <h2 className="font-medium">{t("products.orders.request")}</h2>
          <p className="wrap-anywhere whitespace-pre-wrap">{order.request}</p>
        </section>
      )}
      {order.result && (
        <section className="flex flex-col gap-1">
          <h2 className="font-medium">{t("products.orders.result")}</h2>
          <p className="wrap-anywhere whitespace-pre-wrap">{order.result}</p>
        </section>
      )}
      <ResultFiles
        org={org}
        product={product}
        order={order.id}
        files={files}
        withdrawn={order.state === "withdrawn"}
      />
      <section className="flex flex-col gap-1">
        <h2 className="font-medium">{t("products.orders.steps")}</h2>
        {steps.length === 0 ? (
          <p className="text-muted-foreground">
            {t("products.orders.noSteps")}
          </p>
        ) : (
          <ol className="flex flex-col gap-1">
            {steps.map((step) => (
              <li key={`${step.process}-${step.at}`}>
                {processName(step.process)}{" "}
                <span className="text-muted-foreground">{when(step.at)}</span>
              </li>
            ))}
          </ol>
        )}
      </section>
      <section className="flex flex-col gap-2">
        <h2 className="font-medium">{t("products.orders.conversation")}</h2>
        {messages.length === 0 ? (
          <p className="text-muted-foreground">
            {t("products.orders.noMessages")}
          </p>
        ) : (
          <ul className="flex flex-col gap-2">
            {messages.map((message) => (
              <li key={message.id} className="rounded-md border p-3">
                <div className="text-muted-foreground">
                  {message.author === order.placedBy
                    ? ordererName(t, message.author, people)
                    : nameOf(message.author)}{" "}
                  {when(message.at)}
                  {message.kind === "change" &&
                    ` (${t("products.orders.change")})`}
                </div>
                <p className="wrap-anywhere whitespace-pre-wrap">
                  {message.body}
                </p>
              </li>
            ))}
          </ul>
        )}
        {order.state !== "withdrawn" && (
          <div>
            <SayToOrderer org={org} order={order.id} locale={locale} />
          </div>
        )}
      </section>
    </div>
  );
}
