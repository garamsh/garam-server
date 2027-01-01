import type { Translate } from "@/lib/messages";

/** The bots a dialog acts on: "Scout", "Scout and Ada", "3 bots". */
export function whom(bots: readonly { name: string }[], t: Translate): string {
  if (bots.length === 1) return bots[0].name;
  if (bots.length === 2)
    return `${bots[0].name}${t("shared.and")}${bots[1].name}`;
  return t("console.memberList.countBots", { count: bots.length });
}
