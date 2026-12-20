"use client";

import { useState } from "react";

import type { RoleLinkChoices } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChoiceField } from "./choice-field";

const ROLES = ["owner", "admin", "member"] as const;

const SCOPES = ["organization", "team-or-project"] as const;

type Scope = (typeof SCOPES)[number];

/**
 * The fields of a role link: the role, the scope and so who holds it
 * over what. Only links the platform does not derive from a membership
 * are offered (ADR-0173): an agent, a bot or a group over the
 * organization, or a member over a group or a project. A member's own organization role
 * is its membership's, so no choice here names one. A change of scope
 * clears the principal and the resource, whose choices differ.
 */
export function RoleLinkFields({
  orgGrn,
  choices,
}: {
  /** What an organization-scope link is over. */
  orgGrn: string;
  choices: RoleLinkChoices;
}) {
  const t = useTranslator();
  const [role, setRole] = useState("");
  const [scope, setScope] = useState<Scope>("organization");
  const [principal, setPrincipal] = useState("");
  const [resource, setResource] = useState("");
  const organization = scope === "organization";

  return (
    <div className="flex flex-col gap-4">
      <ChoiceField
        label={t("permissions.link.role")}
        name="role"
        value={role}
        onChange={setRole}
        choices={ROLES.map((value) => ({
          value,
          label: t(`permissions.link.role.${value}`),
        }))}
        unlisted={[]}
        empty=""
      />
      <input type="hidden" name="scope" value={scope} />
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 font-medium">
          {t("permissions.link.whoHolds")}
        </legend>
        {SCOPES.map((option) => (
          <label
            key={option}
            className="flex items-center gap-2.5 rounded-lg border px-3 py-2 has-checked:border-primary"
          >
            <input
              type="radio"
              name="scope-choice"
              value={option}
              checked={scope === option}
              onChange={() => {
                setScope(option);
                setPrincipal("");
                setResource("");
              }}
              className="size-4 accent-primary"
            />
            {t(`permissions.link.scope.${option}`)}
          </label>
        ))}
      </fieldset>
      <ChoiceField
        label={
          organization
            ? t("permissions.link.principalOrg")
            : t("permissions.link.principalScoped")
        }
        name="principal"
        value={principal}
        onChange={setPrincipal}
        choices={
          organization
            ? choices.organizationPrincipals
            : choices.scopedPrincipals
        }
        unlisted={
          organization
            ? choices.unlisted.organizationPrincipals
            : choices.unlisted.scopedPrincipals
        }
        empty={
          organization
            ? t("permissions.link.emptyOrg")
            : t("permissions.link.emptyMember")
        }
      />
      {organization ? (
        <input type="hidden" name="resource" value={orgGrn} />
      ) : (
        <ChoiceField
          label={t("permissions.link.resource")}
          name="resource"
          value={resource}
          onChange={setResource}
          choices={choices.scopedResources}
          unlisted={choices.unlisted.scopedResources}
          empty={t("permissions.link.emptyResource")}
        />
      )}
    </div>
  );
}
