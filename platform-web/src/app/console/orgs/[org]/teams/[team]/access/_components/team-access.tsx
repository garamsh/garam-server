"use client";

import { useActionState, useState, useTransition } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Badge } from "@garam/design/ui/badge";
import { Button } from "@garam/design/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import type { GroupGrant } from "@/features/orgs";
import {
  deleteGroupGrant,
  putGroupGrant,
  type GroupGrantState,
} from "@/features/orgs/actions";
import { Time } from "@/components/time";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../_components/action-dialog";
import { roleLabel } from "../../../../../../_components/role-label";

/** A role a team can be given; `owner` is a person's alone. */
type GrantRole = GroupGrant["role"];

/** Something a team can be given a role on: its organization or a project. */
export type GrantTarget = {
  grn: string;
  name: string;
  kind: "organization" | "project";
};

/** A grant as its row shows it, with the giver's name resolved. */
export type GrantRow = GroupGrant & {
  kind: GrantTarget["kind"];
  /** The giver's name, or their identifier where none is known. */
  grantedByName: string;
};

const idle: GroupGrantState = { status: "idle" };

/**
 * A team's Access tab (ADR-0363): the roles the team gives everyone in
 * it, each on its organization or a project, with who gave it and
 * when. Where the caller may give access, "Give access" gives a role in
 * one step, a row's role is changed in place, and a row is removed
 * after a confirmation. A team holds one role per resource, so giving
 * one where it holds another replaces it.
 */
export function TeamAccess({
  org,
  team,
  grants,
  targets,
  writable,
}: {
  org: string;
  team: string;
  grants: readonly GrantRow[];
  /** What a role can be given on: the organization, then its projects. */
  targets: readonly GrantTarget[];
  writable: boolean;
}) {
  const t = useTranslator();
  return (
    <section aria-labelledby="access-title" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h2 id="access-title" className="text-base">
            {t("teams.grants.title")}
          </h2>
          <p className="text-muted-foreground">{t("teams.grants.note")}</p>
        </div>
        {writable && (
          <GiveAccessDialog org={org} team={team} targets={targets} />
        )}
      </div>
      {grants.length === 0 ? (
        <p className="text-muted-foreground">{t("teams.grants.empty")}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-xl border">
          {grants.map((grant) => (
            <li
              key={grant.resourceGrn}
              className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
            >
              <div className="flex min-w-0 flex-col gap-0.5">
                <span>
                  <span className="font-medium">{grant.resourceName}</span>{" "}
                  <span className="text-muted-foreground">
                    ({t(`teams.grants.kind.${grant.kind}`)})
                  </span>
                </span>
                <span className="text-muted-foreground text-xs">
                  {t("teams.grants.addedBy", { name: grant.grantedByName })} ·{" "}
                  <Time value={grant.grantedAt} />
                </span>
              </div>
              <div className="flex items-center gap-2">
                {writable ? (
                  <>
                    <ChangeGrantRole org={org} team={team} grant={grant} />
                    <RemoveGrantDialog org={org} team={team} grant={grant} />
                  </>
                ) : (
                  <Badge variant="secondary">{roleLabel(t, grant.role)}</Badge>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/** The role picker both the dialog and a row use. */
function RoleSelect({
  value,
  onChange,
  disabled,
  trigger,
}: {
  value: GrantRole;
  onChange: (role: GrantRole) => void;
  disabled?: boolean;
  /** What names the picker: a field's control props or an `aria-label`. */
  trigger: React.ComponentProps<typeof SelectTrigger>;
}) {
  const t = useTranslator();
  return (
    <Select
      value={value}
      disabled={disabled}
      onValueChange={(next) => {
        if (next === "admin" || next === "member") onChange(next);
      }}
    >
      <SelectTrigger {...trigger} className="w-32">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="member">{roleLabel(t, "member")}</SelectItem>
        <SelectItem value="admin">{roleLabel(t, "admin")}</SelectItem>
      </SelectContent>
    </Select>
  );
}

/**
 * Changes a grant's role where it stands: choosing the other role
 * sends it at once, and a refusal is said beside the picker, which
 * returns to the role held.
 */
function ChangeGrantRole({
  org,
  team,
  grant,
}: {
  org: string;
  team: string;
  grant: GrantRow;
}) {
  const t = useTranslator();
  const [state, action] = useActionState(putGroupGrant, idle);
  const [pending, startTransition] = useTransition();
  return (
    <div className="flex items-center gap-2">
      {state.status === "error" && <Refusal>{state.message}</Refusal>}
      <RoleSelect
        value={grant.role}
        disabled={pending}
        trigger={{
          "aria-label": t("teams.grants.roleOn", { name: grant.resourceName }),
        }}
        onChange={(role) => {
          if (role === grant.role) return;
          const form = new FormData();
          form.set("org", org);
          form.set("group", team);
          form.set("resource", grant.resourceGrn);
          form.set("role", role);
          startTransition(() => action(form));
        }}
      />
    </div>
  );
}

/** Removes one grant after a dialog naming what the team loses. */
function RemoveGrantDialog({
  org,
  team,
  grant,
}: {
  org: string;
  team: string;
  grant: GrantRow;
}) {
  const t = useTranslator();
  const role = roleLabel(t, grant.role);
  return (
    <ActionDialog
      trigger={
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-label={t("teams.grants.removeOn", { name: grant.resourceName })}
        >
          {t("teams.grants.remove")}
        </Button>
      }
      title={t("teams.grants.removeTitle", {
        role,
        name: grant.resourceName,
      })}
      description={<p>{t("teams.grants.removeBody")}</p>}
      action={deleteGroupGrant}
      initialState={idle}
      fields={{ org, group: team, resource: grant.resourceGrn }}
      confirmLabel={t("teams.grants.remove")}
      pendingLabel={t("teams.grants.removing")}
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}

/**
 * Gives the team a role on the organization or a project in one step.
 * The organization and Member are chosen until another is, and both
 * are sent from hidden inputs, so the form's reset after a refusal
 * leaves the choice as it was.
 */
function GiveAccessDialog({
  org,
  team,
  targets,
}: {
  org: string;
  team: string;
  targets: readonly GrantTarget[];
}) {
  const t = useTranslator();
  const [resource, setResource] = useState(targets[0]?.grn ?? "");
  const [role, setRole] = useState<GrantRole>("member");
  return (
    <ActionDialog
      trigger={<Button type="button">{t("teams.grants.give")}</Button>}
      title={t("teams.grants.giveTitle")}
      description={<p>{t("teams.grants.giveBody")}</p>}
      action={putGroupGrant}
      initialState={idle}
      fields={{ org, group: team, resource, role }}
      confirmLabel={t("teams.grants.give")}
      pendingLabel={t("teams.grants.giving")}
      done={(state) => state.status !== "error"}
    >
      {() => (
        <div className="flex flex-col gap-4">
          <FormField label={t("teams.grants.on")}>
            {(control) => (
              <Select value={resource} onValueChange={setResource}>
                <SelectTrigger {...control} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {targets.map((target) => (
                    <SelectItem key={target.grn} value={target.grn}>
                      {target.name} ({t(`teams.grants.kind.${target.kind}`)})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </FormField>
          <FormField label={t("teams.grants.role")}>
            {(control) => (
              <RoleSelect value={role} onChange={setRole} trigger={control} />
            )}
          </FormField>
        </div>
      )}
    </ActionDialog>
  );
}
