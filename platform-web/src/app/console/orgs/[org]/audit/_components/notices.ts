import type { AccessLogPage } from "@/features/orgs";
import type { Translate } from "@/lib/messages";

import type { Notices } from "./access-log";

/** What a page says it may be missing. */
export function noticesOf(page: AccessLogPage, t: Translate): Notices {
  return [
    page.openedWithheld && t("accessLog.openedWithheld"),
    page.openedIncomplete && t("accessLog.openedIncomplete"),
    page.deniedIncomplete && t("accessLog.deniedIncomplete"),
    page.qHasMore && t("accessLog.qHasMore"),
  ].filter((said): said is string => Boolean(said));
}
