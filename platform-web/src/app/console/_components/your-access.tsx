import {
  checkPermissions,
  type Permission,
  type PermissionCheck,
} from "@/lib/permission-check";
import {
  explainPermission,
  listPermissionHolders,
  type PermissionExplanation,
} from "@/lib/permission-explanation";

/**
 * The panel that shows a page's access. It words itself through the
 * catalogue, so it lives in the client module `your-access-panel`; the
 * reads behind it stay here, on the server, where the pages call them.
 */
export { YourAccess } from "./your-access-panel";

/**
 * One action a page offers, as the panel names and asks it. `key` is
 * the name the page reads its decision by, so the page and its panel
 * share one check.
 */
export type AccessAction = {
  key: string;
  label: string;
  check: PermissionCheck;
};

export type Holders = Awaited<ReturnType<typeof listPermissionHolders>>;

/** What the panel read for one action. */
export type Reading = {
  action: AccessAction;
  /** The batched check's answer, which stands where nothing explains it. */
  permission: Permission;
  explanation: PermissionExplanation | null;
  holders: Holders | undefined;
};

/**
 * The panel's decisions by the keys the page gave its actions, read the
 * way a page reads `checkPermissions`: an action not asked is unknown.
 */
export function accessDecisions(readings: readonly Reading[]): {
  get(key: string): Permission;
} {
  return {
    get: (key) =>
      readings.find((reading) => reading.action.key === key)?.permission ??
      "unknown",
  };
}

/**
 * Reads what Your access shows for the page's actions: one check for
 * all of them, then each explained, in parallel, and who holds an
 * action only where the policy service denied it. A page awaits it beside its
 * own reads, so the panel adds no round trip after them.
 */
export async function readAccess(
  org: string,
  actions: readonly AccessAction[],
): Promise<Reading[]> {
  const [may, explanations] = await Promise.all([
    checkPermissions(
      org,
      Object.fromEntries(
        actions.map((action, index) => [String(index), action.check]),
      ),
    ),
    Promise.all(actions.map((action) => explainPermission(org, action.check))),
  ]);
  return Promise.all(
    actions.map(async (action, index) => {
      const explanation = explanations[index];
      const holders =
        explanation?.decision === "deny" &&
        explanation.basis === "policy-service"
          ? await listPermissionHolders(org, action.check)
          : undefined;
      return {
        action,
        permission: may.get(String(index)),
        explanation,
        holders,
      };
    }),
  );
}
