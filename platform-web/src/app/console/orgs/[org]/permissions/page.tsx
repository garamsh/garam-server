import type { Metadata } from "next";
import Link from "next/link";

import {
  SettingsButton,
  SettingsEmpty,
  SettingsGroup,
  SettingsPage,
  SettingsRow,
  SettingsSection,
} from "../../../_components/settings/frame";
import {
  getOrg,
  type IamPolicy,
  listIamPolicies,
  lookupProjects,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { NEW_ITEM, orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { roleLabel } from "../../../_components/role-label";
import { SettingsScreen } from "../../../_components/settings/screen";
import { CreateProjectDialog } from "../projects/_components/create-project-dialog";
import { ManagedRules } from "./_components/managed-rules";
import { creatableKinds } from "./_components/policy-actions";
import { POLICY_KIND_LABEL } from "./_components/policy-kind";
import { PolicyStatus } from "./_components/policy-status";

/** Head metadata for the permissions route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

// A row's name as a link, as tall as the smallest target (24px).
const NAME =
  "inline-flex min-h-6 items-center underline-offset-4 outline-none hover:underline focus-visible:underline";

/**
 * The organization's permissions: the rules it is decided by (its role
 * links, guardrails and permits, ADR-0169) and the projects that grant
 * roles of their own, each row opening its own page. A refused list is
 * said, never shown as empty. The organization is read for itself, so
 * one the caller cannot read answers 404 (ADR-0011). Creating is offered
 * unless the server denies it (ADR-0103, ADR-0173).
 */
export default async function PermissionsPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const base = orgHref(org, "permissions");
  const [organization, policies, creatable, projects, permissions] =
    await Promise.all([
      getOrg(org),
      listIamPolicies(org),
      creatableKinds(org),
      lookupProjects(org),
      checkPermissions(org, { project: { action: "iam:project.create" } }),
    ]);
  const unreachable = organization.status === "unreachable";
  // Any value says the platform wrote the rule, one not known here too.
  const written =
    policies.status === "ok"
      ? policies.data.filter((policy) => policy.managedBy === undefined)
      : [];
  const managed =
    policies.status === "ok"
      ? policies.data.filter((policy) => policy.managedBy !== undefined)
      : [];
  const row = (policy: IamPolicy) => (
    <SettingsRow
      key={policy.id}
      title={
        <Link href={`${base}/${policy.id}`} className={NAME}>
          {policy.name}
        </Link>
      }
      detail={`${t(POLICY_KIND_LABEL[policy.kind])}, v${policy.defaultVersion}`}
      wrap
    >
      <PolicyStatus status={policy.status} />
    </SettingsRow>
  );

  return (
    <SettingsScreen>
      <SettingsPage
        title={t("prefs.permissions")}
        action={
          creatable.length > 0 && (
            <SettingsButton asChild>
              <Link href={`${base}/${NEW_ITEM}`}>
                {t("permissions.create")}
              </Link>
            </SettingsButton>
          )
        }
      >
        <SettingsSection
          id="rules"
          title={t("prefs.rules")}
          count={policies.status === "ok" ? written.length : undefined}
        >
          {unreachable || policies.status === "unreachable" ? (
            <ApiUnreachable subject={t("permissions.subject")} />
          ) : policies.status === "forbidden" ? (
            <RefusedRead subject={t("permissions.subject")} />
          ) : policies.data.length === 0 ? (
            <SettingsEmpty>{t("permissions.empty")}</SettingsEmpty>
          ) : (
            <SettingsGroup label={t("prefs.rules")}>
              {written.map(row)}
              {managed.length > 0 && (
                <ManagedRules count={managed.length}>
                  <p className="px-4 py-2 text-xs text-muted-foreground">
                    {t("permissions.managedNote")}
                  </p>
                  {managed.map(row)}
                </ManagedRules>
              )}
            </SettingsGroup>
          )}
        </SettingsSection>
        <SettingsSection
          title={t("projects.title")}
          count={projects.status === "ok" ? projects.data.length : undefined}
          action={
            permissions.get("project") !== "denied" && (
              <CreateProjectDialog org={org} />
            )
          }
        >
          {unreachable || projects.status === "unreachable" ? (
            <ApiUnreachable subject={t("projects.subject")} />
          ) : projects.status === "forbidden" ? (
            <RefusedRead subject={t("projects.subject")} />
          ) : projects.data.length === 0 ? (
            <SettingsEmpty>{t("projects.empty")}</SettingsEmpty>
          ) : (
            <SettingsGroup label={t("projects.title")}>
              {projects.data.map((project) => (
                <SettingsRow
                  key={project.grn}
                  title={
                    <Link
                      href={orgHref(
                        org,
                        `projects/${slugFromGrn(project.grn)}`,
                      )}
                      className={NAME}
                    >
                      {project.name}
                    </Link>
                  }
                  detail={project.roles
                    .map((role) => roleLabel(t, role))
                    .join(", ")}
                  wrap
                />
              ))}
            </SettingsGroup>
          )}
        </SettingsSection>
      </SettingsPage>
    </SettingsScreen>
  );
}
