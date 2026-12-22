import type { ModelRoute } from "@/features/orgs";
import { routeTrouble } from "@/lib/model-route-state";
import type { Translate } from "@/lib/messages";

import { RouteSteps } from "../../../../../_components/route-steps";

/**
 * The model routes the organization's clusters reported, by cluster,
 * name and state (garam ADR-0341). Read only: a route and its key are
 * registered on the cluster, which the three lines on the screen say how to do, and
 * garam takes no key. A route that cannot be used says why.
 */
export function ModelRoutes({
  routes,
  t,
}: {
  routes: ModelRoute[];
  t: Translate;
}) {
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <p className="text-muted-foreground">{t("modelRoutes.intro")}</p>
      <p className="text-muted-foreground">{t("modelRoutes.limits")}</p>
      <RouteSteps t={t} />
      {routes.length === 0 ? (
        <p>{t("modelRoutes.none")}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {routes.map((route) => {
            const trouble = routeTrouble(route.ready);
            return (
              <li
                key={`${route.instanceGrn}/${route.name}`}
                className="flex flex-col gap-1 p-3"
              >
                <span className="font-medium">{route.name}</span>
                <span className="text-muted-foreground">
                  {route.instanceName} · {route.provider} ·{" "}
                  {route.allowedModels.join(", ")}
                </span>
                {trouble === null ? (
                  <span>{t("modelRoutes.ready")}</span>
                ) : (
                  <span className="text-warn">
                    {t(trouble.key, trouble.values)}
                  </span>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
