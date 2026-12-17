"use client";

import { Button } from "@garam/design/ui/button";
import type { RemoveGroupMemberState } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../action-dialog";
import { SCOPE_KIND, type MembershipScope } from "./scope";

const initialState: RemoveGroupMemberState = { status: "idle" };

/**
 * Removes one member from a team or a project, after a dialog naming
 * both. The member keeps its place in the organization and in the
 * others of that kind, and the dialog says so, since that is the
 * question a person about to press it is asking.
 */
export function RemoveMemberDialog({
  org,
  scope,
  member,
  label,
}: {
  org: string;
  scope: MembershipScope;
  member: string;
  label: string;
}) {
  const t = useTranslator();
  const kind = SCOPE_KIND[scope.kind];
  const noun = t(kind.noun);
  return (
    <ActionDialog
      trigger={
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label={t("console.membership.removeAria", {
            label,
            name: scope.name,
          })}
        >
          {t("console.membership.remove")}
        </Button>
      }
      title={t("console.membership.removeTitle", {
        label,
        name: scope.name,
      })}
      description={
        <p>
          {t("console.membership.removeBody", {
            noun,
            plural: t(kind.plural),
          })}
        </p>
      }
      action={kind.remove}
      initialState={initialState}
      fields={{ org, [kind.field]: scope.id, member }}
      confirmLabel={t("console.membership.removeConfirm", { noun })}
      pendingLabel={t("console.membership.removing")}
      destructive
      done={(state) => state.status === "idle"}
    />
  );
}
