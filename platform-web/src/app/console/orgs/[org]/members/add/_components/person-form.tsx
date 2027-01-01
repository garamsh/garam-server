"use client";

import { Check, Copy, MoreHorizontal } from "lucide-react";
import {
  type ReactNode,
  startTransition,
  useActionState,
  useId,
  useState,
} from "react";

import { Refusal } from "@garam/design/components/refusal";
import { useCopy } from "@garam/design/hooks/use-copy";
import { FormRow, FormSheet } from "@garam/design/roles/form.tsx";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { Input } from "@garam/design/ui/input";
import {
  createInvitation,
  type CreateInvitationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { PageHeader } from "../../../../../_components/page-header";
import { roleLabel } from "../../../../../_components/role-label";

const initialState: CreateInvitationState = { status: "idle" };

// A call garam's answer never came back from stays on the page (#1631).
const invite = refuseUnsent(createInvitation);

/** The roles an invitation can carry; owners are not invited. */
type InvitedRole = "member" | "admin";

/** What an invitation can be for this caller. */
export type PersonSetup = {
  /** Whether this garam mails an invitation. */
  mails: boolean;
  /** Whether the caller's own role lets them invite an admin. */
  admins: boolean;
};

/**
 * What garam answered an invitation with: a link to hand over, or the
 * address a mail went to, whose link goes to that mailbox alone
 * (ADR-0359).
 */
export type Sent =
  { url: string; role: InvitedRole } | { email: string; role: InvitedRole };

/**
 * Invites a person. Where this garam sends mail, the person is named by
 * their address and the invitation is mailed; a link is the
 * administrator's fallback. Otherwise the link, copied, is the
 * invitation. garam does not show a link again, so it stays on the page
 * until the page is left; it is never put in a URL or in storage.
 */
export function PersonForm({
  org,
  setup,
  kinds,
  cancel,
  sent,
  onSent,
}: {
  org: string;
  setup: PersonSetup;
  kinds: ReactNode;
  cancel: ReactNode;
  /** Held above this form, so it outlasts a look at the other kind. */
  sent: Sent | undefined;
  onSent: (sent: Sent) => void;
}) {
  const t = useTranslator();
  const id = useId();
  const hydrated = useHydrated();
  const { mails, admins } = setup;
  const [role, setRole] = useState<InvitedRole>("member");
  // The link, or the address a mail went to, is kept from the action
  // itself, once per answer, so nothing replays it on a later render.
  const [state, formAction, pending] = useActionState(
    async (previous: CreateInvitationState, form: FormData) => {
      const next = await invite(previous, form);
      const as = form.get("role") === "admin" ? "admin" : "member";
      if (next.status === "created") {
        const url = `${window.location.origin}/console/invitations/${next.token}`;
        // A browser may refuse a copy this long after the press; the
        // link is shown with its own Copy either way.
        void navigator.clipboard?.writeText(url).catch(() => undefined);
        onSent({ url, role: as });
      }
      const email = form.get("email");
      if (next.status === "mailed" && typeof email === "string") {
        onSent({ email: email.trim(), role: as });
      }
      return next;
    },
    initialState,
  );

  // The fallback: the same invitation with no address, so it is handed
  // over as a link. It skips the form's own check, which asks for one.
  const linkInstead = () => {
    const form = new FormData();
    form.set("org", org);
    form.set("role", role);
    startTransition(() => formAction(form));
  };

  return (
    <>
      <PageHeader title={t("addMember.title")}>
        {cancel}
        {mails && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                disabled={pending}
                aria-label={t("admin.members.more")}
              >
                <MoreHorizontal />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={linkInstead}>
                {t("admin.members.linkInstead")}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        <Button type="submit" form={id} disabled={!hydrated || pending}>
          {mails
            ? pending
              ? t("admin.members.sending")
              : t("admin.members.send")
            : pending
              ? t("admin.members.creating")
              : t("addMember.copyLink")}
        </Button>
      </PageHeader>
      <div data-add-member="">
        {kinds}
        {/* Submitted by hand: React clears a form given an action once it
            answers, and a refused one keeps what was chosen. */}
        <form
          id={id}
          onSubmit={(event) => {
            event.preventDefault();
            const form = new FormData(event.currentTarget);
            startTransition(() => formAction(form));
          }}
        >
          <input type="hidden" name="org" value={org} />
          <FormSheet>
            {mails && (
              <FormRow label={t("admin.members.email")} htmlFor={`${id}-email`}>
                <Input
                  // A mailed address is cleared, so a second press does
                  // not mail it again.
                  key={sent && "email" in sent ? sent.email : ""}
                  id={`${id}-email`}
                  name="email"
                  type="email"
                  required
                  autoFocus
                  autoComplete="off"
                  placeholder="name@example.com"
                  maxLength={254}
                  className="h-9 max-w-90"
                />
              </FormRow>
            )}
            <FormRow label={t("admin.members.role")}>
              <div
                role="radiogroup"
                aria-label={t("admin.members.role")}
                data-roles=""
              >
                {(admins
                  ? (["member", "admin"] as const)
                  : (["member"] as const)
                )
                  // Only an admin or an owner offers a role (ADR-0436).
                  .map((one) => (
                    <label key={one}>
                      <input
                        type="radio"
                        name="role"
                        value={one}
                        checked={role === one}
                        onChange={() => setRole(one)}
                        className="sr-only"
                      />
                      {roleLabel(t, one)}
                      <Check aria-hidden />
                    </label>
                  ))}
              </div>
              {state.status === "error" && <Refusal>{state.message}</Refusal>}
            </FormRow>
            {sent && "url" in sent && <IssuedLink sent={sent} />}
            {sent && "email" in sent && (
              <FormRow label={t("admin.members.sentTitle")}>
                <p role="status" className="text-sm">
                  {t("admin.members.sentBody", {
                    email: sent.email,
                    role: roleLabel(t, sent.role),
                  })}
                </p>
              </FormRow>
            )}
          </FormSheet>
        </form>
      </div>
      {!mails && <p data-add-note="">{t("addMember.expires")}</p>}
    </>
  );
}

/** The link garam issued, to be copied or selected by hand. */
function IssuedLink({ sent }: { sent: { url: string; role: InvitedRole } }) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(sent.url);
  return (
    <FormRow label={t("admin.members.linkTitle")}>
      <p className="text-sm text-muted-foreground">
        {t("shared.admitsAs", { role: roleLabel(t, sent.role) })}
      </p>
      <pre className="max-w-full overflow-auto rounded-lg border bg-muted px-3 py-2 font-mono text-xs break-all whitespace-pre-wrap select-all">
        {sent.url}
      </pre>
      {outcome === "failed" && (
        <Refusal>{t("shared.copyFailedManual")}</Refusal>
      )}
      <Button type="button" variant="outline" onClick={() => void copy()}>
        {outcome === "copied" ? <Check className="text-ok" /> : <Copy />}
        {outcome === "copied" ? t("shared.copied") : t("shared.copy")}
      </Button>
    </FormRow>
  );
}
