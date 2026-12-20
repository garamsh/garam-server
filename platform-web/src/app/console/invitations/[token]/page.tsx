import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import {
  InvitationSummary,
  getInvitationPreview,
  invitedSentence,
  unusableInvitation,
} from "@/features/orgs";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../_components/api-unreachable";
import { PageHeader } from "../../_components/page-header";
import { AcceptInvitationForm } from "./_components/accept-invitation-form";

/**
 * Head metadata for the invitation route, in the request's language. The
 * path is the token, so no link followed from here sends it on as a
 * referrer.
 */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("invitation.pageTitle"),
    referrer: "no-referrer",
  };
}

type Params = { params: Promise<{ token: string }> };

/**
 * Where an invitation link lands, inside the shell (ADR-0011). It reads
 * the invitation first and offers to accept only one that can still be
 * used, naming the organization and the role it admits to; a used, an
 * expired or an unknown one says so with no Accept button.
 */
export default async function InvitationPage({ params }: Params) {
  const t = translator(await readLocale());
  const { token } = await params;
  const read = await getInvitationPreview(token);

  if (read.status === "unreachable") {
    return (
      <>
        <PageHeader
          title={t("invitation.title")}
          description={t("invitation.description")}
        />
        <ApiUnreachable subject={t("invitation.subject")} />
      </>
    );
  }

  const unusable = unusableInvitation(t, read);
  if (unusable !== null || read.status !== "found") {
    return (
      <>
        <PageHeader
          title={unusable?.title ?? t("invitation.title")}
          description={unusable?.body ?? ""}
        />
        <div>
          <Button asChild variant="outline">
            <Link href="/console/orgs">{t("invitation.goToOrgs")}</Link>
          </Button>
        </div>
      </>
    );
  }

  const { invitation } = read;
  return (
    <>
      <PageHeader
        title={t("invitation.joinTitle", { org: invitation.orgName })}
        description={`${invitedSentence(t, invitation)} ${t("invitation.accepting")}`}
      />
      <div className="flex max-w-md flex-col gap-4">
        <InvitationSummary t={t} invitation={invitation} />
        <AcceptInvitationForm token={token} orgName={invitation.orgName} />
      </div>
    </>
  );
}
