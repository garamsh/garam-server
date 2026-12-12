import { Package } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { lookupOrgMembers, lookupProducts, slugFromGrn } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { Badge } from "@garam/design/ui/badge";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { EmptyState } from "../../../_components/empty-state";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { NewProduct } from "./_components/new-product";

/** Head metadata for the products route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("products.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The organization's products (ADR-0266), each with how many items are
 * open on it and whether the Store shows it. Making one is offered to
 * whoever the server does not deny `iam:product.manage`.
 */
export default async function ProductsPage({ params }: Params) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [products, members, permissions] = await Promise.all([
    lookupProducts(org),
    lookupOrgMembers(org),
    checkPermissions(org, { make: { action: "iam:product.manage" } }),
  ]);

  if (products.status === "unreachable") {
    return (
      <ListPage title={t("products.title")}>
        <ApiUnreachable subject={t("products.subject")} />
      </ListPage>
    );
  }

  const make =
    permissions.get("make") === "denied" ||
    members.status !== "ok" ? undefined : (
      <NewProduct
        org={org}
        locale={locale}
        members={members.data.map((member) => ({
          grn: member.userGrn,
          label: member.nickname ?? slugFromGrn(member.userGrn),
        }))}
      />
    );

  return (
    <ListPage
      title={t("products.title")}
      count={products.status === "ok" ? products.data.length : undefined}
      primaryAction={make}
    >
      {products.status === "forbidden" ? (
        <RefusedRead subject={t("products.subject")} />
      ) : products.data.length === 0 ? (
        <EmptyState icon={Package} title={t("products.empty")} />
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {products.data.map((product) => (
            <li key={product.id}>
              <Link
                href={`/console/orgs/${org}/products/${product.id}`}
                className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 hover:bg-muted/50 focus-visible:bg-muted/50"
              >
                <span className="font-medium wrap-anywhere">
                  {product.name}
                </span>
                <span className="flex items-center gap-2 text-muted-foreground">
                  <span>
                    {t("products.open", { count: product.openItems })}
                  </span>
                  <Badge variant={product.published ? "default" : "secondary"}>
                    {product.published
                      ? t("products.inStore")
                      : t("products.notInStore")}
                  </Badge>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </ListPage>
  );
}
