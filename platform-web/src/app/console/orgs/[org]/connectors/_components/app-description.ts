import type { App } from "@/features/orgs";
import type { MessageKey, Translate } from "@/lib/messages";

// The apps the platform registered, whose descriptions it keeps in
// English alone.
const KNOWN: Readonly<Record<string, MessageKey>> = {
  "grn:root/iam/app/cowork": "apps.platform.cowork",
  "grn:root/iam/app/codehub": "apps.platform.codehub",
  "grn:root/iam/app/garam-bot-connector": "apps.platform.botConnector",
  "grn:root/iam/app/garam-default-cluster": "apps.platform.defaultCluster",
};

/**
 * An app's description: in the screen's language for one the platform
 * registered, and as registered for any other.
 */
export function appDescription(
  t: Translate,
  app: Pick<App, "grn" | "description">,
): string {
  const key = KNOWN[app.grn];
  return key ? t(key) : app.description;
}
