import type { Metadata } from "next";

import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { listConsoleOrgs } from "../../../../_components/console-orgs";
import { mayAdminister } from "../../../../_components/shell-menu";

/**
 * The title of a products route, under the menu it is drawn with: a
 * member's settings, or else the garam console (ADR-0466).
 */
export async function productsMetadata(org: string): Promise<Metadata> {
  const [locale, read] = await Promise.all([readLocale(), listConsoleOrgs()]);
  const role =
    read.status === "ok"
      ? read.orgs.find((one) => one.slug === org)?.role
      : undefined;
  return role !== undefined && !mayAdminister(role)
    ? { title: translator(locale)("products.pageTitle") }
    : CONSOLE_METADATA;
}
