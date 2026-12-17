import { slugFromGrn } from "@/features/orgs";
import type { translator } from "@/lib/messages";

/** Who an order is from: a person, an organization or a bot, by name. */
export function fromLabel(
  t: ReturnType<typeof translator>,
  kind: "me" | "organization" | "bot",
  who: string,
): string {
  const name = slugFromGrn(who);
  return kind === "me"
    ? t("products.orders.fromPerson", { who: name })
    : kind === "organization"
      ? t("products.orders.fromOrganization", { who: name })
      : t("products.orders.fromBot", { who: name });
}
