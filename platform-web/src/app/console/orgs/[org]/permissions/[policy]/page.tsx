import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import {
  getIamPolicy,
  getOrg,
  isPerson,
  lookupOrgMembers,
  personNames,
} from "@/features/orgs";
import { layOutPolicies } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { Outcome, OutcomeProvider } from "../../../../_components/outcome";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { DetailPage } from "../../../../_components/templates/detail-page";
import { WRITE_ACTION } from "../_components/policy-actions";
import { POLICY_KIND_LABEL } from "../_components/policy-kind";
import { PolicyStatus } from "../_components/policy-status";
import { ActivatePolicyDialog } from "./_components/activate-policy-dialog";
import { DeletePolicyDialog } from "./_components/delete-policy-dialog";
import { PolicyBody } from "./_components/policy-body";
import { VersionTable } from "./_components/version-table";

/** Head metadata for a policy's route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("permissions.page.pageTitle"),
  };
}

type Params = { params: Promise<{ org: string; policy: string }> };

/** The actions `WRITE_ACTION` names, each once, on the organization. */
function asked() {
  const actions = new Set(
    Object.values(WRITE_ACTION).flatMap(({ write, remove }) => [write, remove]),
  );
  return Object.fromEntries([...actions].map((action) => [action, { action }]));
}

/** The page's header where no policy could be shown. */
function Unshown({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={title} />
      {children}
    </div>
  );
}

/**
 * One policy, on the Detail template: its default version's body, its
 * versions, and deleting it in the danger zone (ADR-0169). A guardrail
 * or a permit shows its Cedar text read-only, and a role link its role,
 * scope, principal and resource. A guardrail or a permit offers a new
 * version, written on a page of its own.
 *
 * The kind decides which action each write is taken as, so the server
 * is asked once for them all, on the organization, beside the read, and
 * only an explicit deny withdraws a control (ADR-0103). The policy
 * service enforces every write either way.
 */
export default async function PolicyPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org, policy: slug } = await params;
  const [organization, read, permissions, members] = await Promise.all([
    getOrg(org),
    getIamPolicy(org, slug),
    checkPermissions(org, asked()),
    lookupOrgMembers(org),
  ]);

  if (organization.status === "unreachable" || read.status === "unreachable") {
    return (
      <Unshown title={t("permissions.page.title")}>
        <ApiUnreachable subject={t("permissions.page.subject")} />
      </Unshown>
    );
  }
  if (read.status === "forbidden") {
    return (
      <Unshown title={t("permissions.page.title")}>
        <RefusedRead subject={t("permissions.page.subject")} />
      </Unshown>
    );
  }

  const { policy, versions } = read.data;
  const actions = WRITE_ACTION[policy.kind];
  const canWrite = permissions.get(actions.write) !== "denied";
  const canRemove = permissions.get(actions.remove) !== "denied";
  const nameOf = personNames(t, members);
  const active = policy.status === "active";
  const defaultVersion = versions.find(
    (version) => version.version === policy.defaultVersion,
  );
  let definition = defaultVersion?.body;
  if (definition !== undefined && definition.kind !== "role-link") {
    const [text] = await layOutPolicies(org, definition.kind, [
      definition.text,
    ]);
    definition = { kind: definition.kind, text };
  }

  return (
    <OutcomeProvider>
      <DetailPage
        name={policy.name}
        idLabel={t("permissions.page.id")}
        id={policy.id}
        status={<PolicyStatus status={policy.status} />}
        facts={[
          {
            term: t("permissions.col.kind"),
            description: t(POLICY_KIND_LABEL[policy.kind]),
          },
          {
            term: t("permissions.col.defaultVersion"),
            description: (
              <span className="font-mono tabular-nums">
                v{policy.defaultVersion}
              </span>
            ),
          },
        ]}
        actions={
          <>
            <Outcome area="lifecycle" />
            {policy.kind !== "role-link" && canWrite && (
              <Button asChild variant="outline">
                <Link
                  href={`${orgHref(org, "permissions")}/${policy.id}/new-version`}
                >
                  {t("permissions.page.newVersion")}
                </Link>
              </Button>
            )}
            {!active && canWrite && (
              <ActivatePolicyDialog
                org={org}
                policy={policy.id}
                policyName={policy.name}
                version={policy.defaultVersion}
              />
            )}
          </>
        }
        tabs={[
          {
            value: "definition",
            label: t("permissions.page.definition"),
            content:
              definition === undefined ? (
                <p className="text-muted-foreground">
                  {t("permissions.page.missingDefault", {
                    version: policy.defaultVersion,
                  })}
                </p>
              ) : (
                <PolicyBody body={definition} />
              ),
          },
          {
            value: "versions",
            label: t("permissions.page.versions", { count: versions.length }),
            content: (
              <>
                <Outcome area="versions" />
                <VersionTable
                  rows={versions.map((version) => ({
                    version: version.version,
                    body: version.body,
                    author: isPerson(version.createdBy)
                      ? nameOf(version.createdBy)
                      : version.createdBy,
                  }))}
                  context={{
                    org,
                    policy: policy.id,
                    kind: policy.kind,
                    defaultVersion: policy.defaultVersion,
                    defaultBody: defaultVersion?.body,
                    active,
                    canWrite,
                  }}
                />
              </>
            ),
          },
        ]}
        dangerZone={
          canRemove
            ? [
                {
                  title: t("permissions.page.delete"),
                  control: (
                    <DeletePolicyDialog
                      org={org}
                      policy={policy.id}
                      policyName={policy.name}
                    />
                  ),
                },
              ]
            : undefined
        }
      />
    </OutcomeProvider>
  );
}
