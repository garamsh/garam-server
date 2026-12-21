import type { Translate } from "@/lib/messages";

/**
 * How a model route and its key are registered, in three lines: the
 * steps are the cluster's administrator's, and garam takes no key
 * (garam ADR-0341). They stand on the screen rather than behind a link
 * to a design document.
 */
export function RouteSteps({ t }: { t: Translate }) {
  return (
    <ol className="flex list-decimal flex-col gap-1 pl-5 text-muted-foreground">
      <li>{t("modelRoutes.step1")}</li>
      <li>{t("modelRoutes.step2")}</li>
      <li>{t("modelRoutes.step3")}</li>
    </ol>
  );
}
