"use client";

import { VIEWS } from "@garam/design/cowork/editor/keys.ts";
import type { ViewType } from "@garam/design/cowork/port/model.ts";

import { useTranslator } from "@/lib/messages/locale-context";

import { usePageAction } from "../page-actions";

/** Lists the page's four views in the palette (ADR-0390). */
export function ViewActions({
  showView,
}: {
  showView: (view: ViewType) => void;
}) {
  return VIEWS.map((view, i) => (
    <ViewAction key={view} view={view} digit={i + 1} showView={showView} />
  ));
}

function ViewAction({
  view,
  digit,
  showView,
}: {
  view: ViewType;
  digit: number;
  showView: (view: ViewType) => void;
}) {
  const t = useTranslator();
  usePageAction(
    {
      label: t("cowork.w.viewAs", { view: t(`cowork.w.view.${view}`) }),
      consequence: `Ctrl Alt ${digit}`,
    },
    () => showView(view),
  );
  return null;
}
