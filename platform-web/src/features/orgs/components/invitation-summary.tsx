import { Building2 } from "lucide-react";

import type { Translate } from "@/lib/messages";

import type {
  InvitationPreview,
  InvitationPreviewRead,
} from "../api/invitation-preview";

/** A role as a sentence reads it, with its article in English: "an admin". */
export function roleWithArticle(
  t: Translate,
  role: InvitationPreview["role"],
): string {
  return t(`invitation.role.${role}`);
}

/** The sentence a usable invitation is introduced with. */
export function invitedSentence(
  t: Translate,
  invitation: InvitationPreview,
): string {
  return t("invitation.invited", {
    org: invitation.orgName,
    role: roleWithArticle(t, invitation.role),
  });
}

/**
 * What a page says in place of an invitation it cannot offer to accept:
 * one already used, one past its expiry, or a token garam does not
 * hold. A usable invitation, and a read with no answer, have none.
 */
export function unusableInvitation(
  t: Translate,
  read: InvitationPreviewRead,
): { title: string; body: string } | null {
  if (read.status === "not-found") {
    return {
      title: t("invitation.notFound.title"),
      body: t("invitation.notFound.body"),
    };
  }
  if (read.status !== "found") return null;
  const { invitation } = read;
  switch (invitation.state) {
    case "accepted":
      return {
        title: t("invitation.used.title"),
        body: t("invitation.used.body", { org: invitation.orgName }),
      };
    case "expired":
      return {
        title: t("invitation.expired.title"),
        body: t("invitation.expired.body", { org: invitation.orgName }),
      };
    case "pending":
      return null;
  }
}

/**
 * The organization and role a usable invitation admits to, as a panel
 * the sign-in, register and invitation pages open with. The org is named
 * and never addressed by its identifier.
 */
export function InvitationSummary({
  t,
  invitation,
}: {
  t: Translate;
  invitation: InvitationPreview;
}) {
  return (
    <div className="flex items-center gap-3 rounded-lg border border-border bg-muted/40 p-3">
      <span
        aria-hidden
        className="flex size-9 shrink-0 items-center justify-center rounded-md border border-border bg-background"
      >
        <Building2 className="size-4 text-muted-foreground" strokeWidth={1.5} />
      </span>
      <div className="flex min-w-0 flex-col">
        <span className="truncate text-sm font-medium">
          {invitation.orgName}
        </span>
        <span className="text-xs text-muted-foreground">
          {t("invitation.joiningAs", {
            role: roleWithArticle(t, invitation.role),
          })}
        </span>
      </div>
    </div>
  );
}
