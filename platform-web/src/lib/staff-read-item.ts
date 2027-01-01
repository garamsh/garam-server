import { parseGrn } from "@/lib/grn";
import type { MessageKey, Translate } from "@/lib/messages";

const KIND: Record<string, MessageKey> = {
  document: "accessLog.one.documents",
  task: "accessLog.one.tasks",
  bot: "accessLog.one.bots",
  group: "accessLog.one.teams",
  project: "accessLog.one.projects",
};

/**
 * What garam's staff read, of a line of kind `staff`. One the reader may
 * not read comes without a name, and is said by what it is and the last
 * six letters of its ID.
 */
export function staffReadItem(
  t: Translate,
  item: { grn: string; name?: string } | undefined,
  organization: string,
): string {
  const name = item && parseGrn(item.grn);
  if (!name || name.serviceType === "org") {
    return t("accessLog.allOf", { org: organization });
  }
  const kind = KIND[name.serviceType];
  return (
    item.name ??
    t("accessLog.unnamed", {
      kind: kind ? t(kind) : t("accessLog.other"),
      tail: name.identifier.slice(-6),
    })
  );
}
