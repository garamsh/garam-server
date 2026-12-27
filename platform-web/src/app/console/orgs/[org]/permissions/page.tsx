import { ChevronRight } from "lucide-react";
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
  lookupGroups,
  lookupOrgMembers,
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
import {
  type ManagedGroup,
  ManagedRuleGroup,
} from "./_components/managed-rules";
import { creatableKinds } from "./_components/policy-actions";
import { POLICY_KIND_LABEL } from "./_components/policy-kind";
import { PolicyStatus } from "./_components/policy-status";

/** Head metadata for the permissions route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("permissions.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

// What writes a rule, in the order the groups stand; any other value
// falls in the last one. A group without rows only says what it is.
const GROUPS = [
  { key: "members", rows: true, links: true },
  { key: "bots", rows: false, links: false },
  { key: "documents", rows: true, links: false },
  { key: "clusters", rows: false, links: false },
  { key: "other", rows: true, links: true },
] as const;

// A row's name as a link, as tall as the smallest target (24px).
const NAME =
  "inline-flex min-h-6 items-center underline-offset-4 outline-none hover:underline focus-visible:underline";

/**
 * The organization's permissions: the rules it is decided by (its role
 * links, guardrails and permits, ADR-0169) and the projects that grant
 * roles of their own. A rule a person wrote is a row that opens its own
 * page; the platform's are folded by what wrote them. A refused list is
 * said, never shown as empty. The organization is read for itself, so
 * one the caller cannot read answers 404 (ADR-0011). Creating is offered
 * unless the server denies it (ADR-0103, ADR-0173).
 */
export default async function PermissionsPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const base = orgHref(org, "permissions");
  const [
    organization,
    policies,
    creatable,
    projects,
    permissions,
    members,
    teams,
  ] = await Promise.all([
    getOrg(org),
    listIamPolicies(org),
    creatableKinds(org),
    lookupProjects(org),
    checkPermissions(org, { project: { action: "iam:project.create" } }),
    lookupOrgMembers(org),
    lookupGroups(org),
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
  const groups: ManagedGroup[] = GROUPS.flatMap(({ key, rows, links }) => {
    const rules = managed.filter((policy) =>
      key === "other"
        ? !GROUPS.some((group) => group.key === policy.managedBy)
        : policy.managedBy === key,
    );
    if (rules.length === 0) return [];
    return [
      {
        key,
        title: t(`permissions.group.${key}`),
        about: t(`permissions.group.${key}.about`),
        count: rules.length,
        links,
        rules: rows
          ? rules.map(({ id, name }) => ({ id, name, href: `${base}/${id}` }))
          : undefined,
      },
    ];
  });
  // A rule is said as a sentence only where every name in it is known.
  const names: Record<string, string> = {};
  if (members.status === "ok") {
    for (const { userGrn, nickname } of members.data) {
      if (nickname) names[userGrn] = nickname;
    }
  }
  for (const read of [teams, projects]) {
    if (read.status !== "ok") continue;
    for (const { grn, name } of read.data) names[grn] = name;
  }
  const row = (policy: IamPolicy) => (
    <SettingsRow
      key={policy.id}
      title={
        <Link href={`${base}/${policy.id}`} className={NAME}>
          {policy.name}
        </Link>
      }
      detail={t(POLICY_KIND_LABEL[policy.kind])}
      wrap
    >
      {policy.status === "draft" && <PolicyStatus status={policy.status} />}
      <ChevronRight aria-hidden className="size-4 text-muted-foreground" />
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
          title={t("permissions.written")}
          count={policies.status === "ok" ? written.length : undefined}
        >
          {unreachable || policies.status === "unreachable" ? (
            <ApiUnreachable subject={t("permissions.subject")} />
          ) : policies.status === "forbidden" ? (
            <RefusedRead subject={t("permissions.subject")} />
          ) : policies.data.length === 0 ? (
            <SettingsEmpty>{t("permissions.empty")}</SettingsEmpty>
          ) : written.length === 0 ? (
            <SettingsEmpty>{t("permissions.written.empty")}</SettingsEmpty>
          ) : (
            <SettingsGroup label={t("permissions.written")}>
              {written.map(row)}
            </SettingsGroup>
          )}
        </SettingsSection>
        {!unreachable && groups.length > 0 && (
          <SettingsSection title={t("permissions.managed")}>
            <SettingsGroup label={t("permissions.managed")}>
              {groups.map((group) => (
                <ManagedRuleGroup
                  key={group.key}
                  org={org}
                  group={group}
                  names={names}
                />
              ))}
            </SettingsGroup>
          </SettingsSection>
        )}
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
