import type { App, InstanceKey } from "@/features/orgs";
import type { StatusTone } from "@/components/status-dot";
import type { MessageKey } from "@/lib/messages";

/** How many instances an app runs, as the catalogue key of its word. */
export const INSTANCES_LABEL: Record<App["instances"], MessageKey> = {
  none: "apps.instances.none",
  one: "apps.instances.one",
  many: "apps.instances.many",
};

/** Who may see an app, as the catalogue key of its word. */
export const VISIBILITY_LABEL: Record<App["visibility"], MessageKey> = {
  private: "apps.visibility.private",
  public: "apps.visibility.public",
};

/** Where one instance key stands (ADR-0184 decision 7). */
export const KEY_STATUS: Record<
  InstanceKey["state"],
  { tone: StatusTone; label: MessageKey }
> = {
  active: { tone: "ok", label: "apps.key.active" },
  retiring: { tone: "warn", label: "apps.key.retiring" },
  revoked: { tone: "neutral", label: "apps.key.revoked" },
};
