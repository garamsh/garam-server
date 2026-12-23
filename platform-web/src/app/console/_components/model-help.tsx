"use client";

import { useTranslator } from "@/lib/messages/locale-context";

/** Where garam's guide says how a cluster is given a model. */
const MODEL_SETUP_GUIDE =
  "https://github.com/garamsh/garam/blob/dev/docs/guides/organization-cluster.md#2-give-the-cluster-its-model-keys";

/**
 * What a person can do where no model can be used: the guide for one who
 * manages clusters, and whom to ask for anyone else.
 */
export function ModelHelp({ canManage }: { canManage: boolean }) {
  const t = useTranslator();
  if (!canManage) {
    return <p className="text-muted-foreground">{t("orgBots.modelAsk")}</p>;
  }
  return (
    <a
      href={MODEL_SETUP_GUIDE}
      target="_blank"
      rel="noreferrer"
      className="underline underline-offset-4"
    >
      {t("orgBots.modelSetup")}
    </a>
  );
}
