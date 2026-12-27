import type { Metadata } from "next";
import Link from "next/link";

import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import { getIamPolicy, getOrg, readPolicyNames } from "@/features/orgs";
import { layOutPolicies } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import { orgHref } from "../../../../../_components/navigation";
import { PageHeader } from "../../../../../_components/page-header";
import { RefusedRead } from "../../../../../_components/refused-read";
import { WRITE_ACTION } from "../../_components/policy-actions";
import { NewVersionForm } from "./_components/new-version-form";

/** Head metadata for this route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("permissions.newVersion.pageTitle"),
  };
}

type Params = { params: Promise<{ org: string; policy: string }> };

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
 * Writes the next version of a guardrail or a permit (ADR-0173). The
 * form starts from the text the policy decides by, laid out, which is
 * no edit of it. A role link takes
 * no version, since a changed link is a new one, so its page says so
 * in place of a form. The server is asked on the organization whether
 * the caller may write, as the policy's own page asks, and only an
 * explicit deny withdraws the form; the policy service enforces the
 * write either way.
 */
export default async function NewVersionPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org, policy: slug } = await params;
  const [organization, read] = await Promise.all([
    getOrg(org),
    getIamPolicy(org, slug),
  ]);
  if (organization.status === "unreachable" || read.status === "unreachable") {
    return (
      <Unshown title={t("permissions.newVersion.title")}>
        <ApiUnreachable subject={t("permissions.page.subject")} />
      </Unshown>
    );
  }
  if (read.status === "forbidden") {
    return (
      <Unshown title={t("permissions.newVersion.title")}>
        <RefusedRead subject={t("permissions.page.subject")} />
      </Unshown>
    );
  }

  const { policy, versions } = read.data;
  const back = `${orgHref(org, "permissions")}/${policy.id}`;
  const action = WRITE_ACTION[policy.kind].write;
  const permissions = await checkPermissions(org, { write: { action } });
  const current = versions.find(
    (version) => version.version === policy.defaultVersion,
  )?.body;

  if (policy.kind !== "role-link" && permissions.get("write") !== "denied") {
    const stored = current?.kind === policy.kind ? current.text : "";
    const [startingText] =
      stored === "" ? [""] : await layOutPolicies(org, policy.kind, [stored]);
    return (
      <NewVersionForm
        org={org}
        policy={policy.id}
        name={policy.name}
        kind={policy.kind}
        startingText={startingText}
        names={await readPolicyNames(org, organization.data)}
      />
    );
  }

  const content =
    policy.kind === "role-link" ? (
      <div className="flex flex-col gap-3">
        <Banner tone="info" title={t("permissions.newVersion.roleLinkTitle")}>
          {t("permissions.newVersion.roleLinkBody")}
        </Banner>
        <div>
          <Button asChild variant="ghost">
            <Link href={back}>{t("permissions.newVersion.back")}</Link>
          </Button>
        </div>
      </div>
    ) : (
      <Banner tone="info" title={t("permissions.newVersion.denied")} />
    );

  return (
    <Unshown title={t("permissions.newVersion.heading", { name: policy.name })}>
      {content}
    </Unshown>
  );
}
