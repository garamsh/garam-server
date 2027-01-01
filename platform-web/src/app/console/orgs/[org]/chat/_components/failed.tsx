import Link from "next/link";

import type { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";

import { orgHref } from "../../../../_components/navigation";

/**
 * What a bot's task failed for, by the reason its answer holds (garam
 * ADR-0491), and whether what mends it is the organization's key.
 */
const FAILED = {
  balanceEmpty: { said: "chat.failed.balanceEmpty", key: true },
  credentialRefused: { said: "chat.failed.credentialRefused", key: true },
  usageLimit: { said: "chat.failed.usageLimit", key: false },
} as const;

/** The reason's words, or undefined for one this console does not know. */
export function failedSaid(reason: string | undefined) {
  return Object.hasOwn(FAILED, reason ?? "")
    ? FAILED[reason as keyof typeof FAILED]
    : undefined;
}

/**
 * The line of a bot's answer whose task failed: why, and, where the
 * organization's key is what mends it, the way there for who may change
 * it and whom to tell for everyone else.
 */
export function Failed({
  failure,
  org,
  mayConnect,
  t,
}: {
  failure: NonNullable<ReturnType<typeof failedSaid>>;
  org: string;
  /** Whether the reader may change what the organization connects. */
  mayConnect: boolean;
  t: ReturnType<typeof translator>;
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
      <p>
        {t(failure.said)}
        {failure.key && !mayConnect && <> {t("chat.failed.tell")}</>}
      </p>
      {failure.key && mayConnect && (
        <Button asChild variant="ghost" size="sm" className="max-md:h-11">
          <Link href={orgHref(org, "connectors")}>
            {t("chat.failed.connectors")}
          </Link>
        </Button>
      )}
    </div>
  );
}
