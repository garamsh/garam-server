"use client";

import Link from "next/link";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";

import type { ControlBlock } from "./control-notice";

/**
 * What a disabled control service panel shows: the reason, and a link
 * to the page that fixes it where one does. `operatorsHref` is the path
 * the organization's cluster pages sit under, which the calling page
 * names; their list is a group of the Connectors screen.
 */
export function ControlNotice({
  operatorsHref,
  reason,
  fix,
}: { operatorsHref: string } & ControlBlock) {
  const t = useTranslator();
  const listHref = operatorsHref.replace(/\/clusters$/, "#bot-clusters");
  return (
    <Banner
      tone="warn"
      title={t("shared.controlBlockedTitle")}
      action={
        fix.at === "none" ? undefined : (
          <Button asChild variant="outline" size="sm">
            <Link
              href={
                fix.at === "operators"
                  ? listHref
                  : `${operatorsHref}/${fix.identifier}`
              }
            >
              {fix.at === "operators"
                ? t("shared.openPlaces")
                : t("shared.openCluster")}
            </Link>
          </Button>
        )
      }
    >
      {reason}
    </Banner>
  );
}
