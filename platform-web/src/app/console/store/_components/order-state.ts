import type { ProductOrder } from "@/features/orgs";
import type { Translate } from "@/lib/messages";

/**
 * The words an order wears: that it is the orderer's turn when the
 * maker spoke last, and where it stands otherwise (mockup 9).
 */
export function orderStateText(
  t: Translate,
  order: Pick<ProductOrder, "state" | "turn">,
): string {
  return order.state === "open" && order.turn === "orderer"
    ? t("store.order.turn.orderer")
    : t(`store.order.state.${order.state}`);
}
