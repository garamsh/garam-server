"use client";

import { Button } from "@garam/design/ui/button";
import {
  deleteProject,
  type DeleteProjectState,
} from "@/features/orgs/actions";

import { ActionDialog } from "../../../../../_components/action-dialog";

import { useTranslator } from "@/lib/messages/locale-context";

const initialState: DeleteProjectState = { status: "idle" };

/**
 * Deletes the project once its name is typed. garam brings a deleted
 * project back by no route, and an agent's GRN names the project it
 * was minted in (ADR-0001), so one click is not enough. A deleted
 * project opens the list.
 */
export function DeleteProjectDialog({
  org,
  project,
  projectName,
  memberships,
}: {
  org: string;
  project: string;
  projectName: string;
  /** How many memberships go with it, as a phrase. */
  memberships: string;
}) {
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="destructive">
          {t("projects.delete")}
        </Button>
      }
      title={t("teams.delete.title", { name: projectName })}
      description={<p>{t("teams.delete.body", { memberships })}</p>}
      action={deleteProject}
      initialState={initialState}
      fields={{ org, project }}
      typed={{ phrase: projectName }}
      command={{
        label: t("projects.delete"),
        consequence: t("projects.delete.consequence"),
      }}
      confirmLabel={t("projects.delete")}
      pendingLabel={t("teams.delete.pending")}
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}
