"use client";

import { Check, Copy, Link2, UserPlus } from "lucide-react";
import { useActionState, useEffect, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@garam/design/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@garam/design/ui/select";
import {
  createInvitation,
  type CreateInvitationState,
} from "@/features/orgs/actions";
import { useCopy } from "@/hooks/use-copy";
import { refuseUnsent } from "@/lib/unsent-action";

import { useTranslator } from "@/lib/messages/locale-context";
import { roleLabel } from "../../../../_components/role-label";

const initialState: CreateInvitationState = { status: "idle" };

// A call garam's answer never came back from stays in the dialog
// (#1631).
const invite = refuseUnsent(createInvitation);

/** The roles an invitation can carry; owners are not invited. */
type InvitedRole = "member" | "admin";

/** A link garam issued, and the role it admits as. */
type Issued = { url: string; role: InvitedRole };

/** How long the copied mark stays on the link's button. */
const COPIED_FOR_MS = 2000;

/**
 * Invites a person: the role they join as, then the link that admits
 * them. garam sends no email, so the link is the invitation. It is not
 * a key (ADR-0357): it admits one person once, an administrator can
 * revoke it and make another, so it is shown in the dialog with no
 * acknowledgement to tick, and Copy closes the dialog. garam does not
 * show a link again, so the page keeps the last one in memory and
 * offers it again beside Invite until the page is left; it is never
 * put in a URL or in storage.
 */
export function InviteDialog({
  org,
  defaultOpen = false,
}: {
  org: string;
  /** Opens it on arrival: `?invite` on the members page asks for that. */
  defaultOpen?: boolean;
}) {
  const t = useTranslator();
  const [view, setView] = useState<"form" | "link" | null>(
    defaultOpen ? "form" : null,
  );
  const [issued, setIssued] = useState<Issued | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const reset = setTimeout(() => setCopied(false), COPIED_FOR_MS);
    return () => clearTimeout(reset);
  }, [copied]);

  return (
    <div className="flex flex-wrap items-center gap-2">
      {issued && (
        <Button type="button" variant="outline" onClick={() => setView("link")}>
          {copied ? <Check className="text-ok" /> : <Link2 />}
          {copied ? t("shared.copied") : t("admin.members.linkTitle")}
        </Button>
      )}
      <span aria-live="polite" className="sr-only">
        {copied ? t("shared.copied") : ""}
      </span>
      <Button type="button" onClick={() => setView("form")}>
        <UserPlus />
        {t("admin.members.invite")}
      </Button>
      <Dialog
        open={view !== null}
        onOpenChange={(open) => {
          if (!open) setView(null);
        }}
      >
        {view === "link" && issued ? (
          <LinkView
            issued={issued}
            onCopied={() => {
              setCopied(true);
              setView(null);
            }}
          />
        ) : (
          <DialogContent
            aria-describedby={undefined}
            className="grid-cols-[minmax(0,1fr)] sm:max-w-md"
          >
            <DialogHeader>
              <DialogTitle>{t("admin.members.dialogTitle")}</DialogTitle>
            </DialogHeader>
            <InviteForm
              org={org}
              onIssued={(link) => {
                setIssued(link);
                setView("link");
              }}
            />
          </DialogContent>
        )}
      </Dialog>
    </div>
  );
}

/**
 * The link garam issued, with Copy first. A copy that lands closes the
 * dialog; one the browser refused says so and leaves the link to be
 * selected by hand.
 */
function LinkView({
  issued,
  onCopied,
}: {
  issued: Issued;
  onCopied: () => void;
}) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(issued.url);
  return (
    <DialogContent className="grid-cols-[minmax(0,1fr)] sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{t("admin.members.linkTitle")}</DialogTitle>
        <DialogDescription>
          {t("shared.admitsAs", { role: roleLabel(t, issued.role) })}
        </DialogDescription>
      </DialogHeader>
      <pre className="overflow-auto rounded-lg border bg-muted px-3 py-2 font-mono text-xs break-all whitespace-pre-wrap select-all">
        {issued.url}
      </pre>
      {outcome === "failed" && (
        <Refusal>{t("shared.copyFailedManual")}</Refusal>
      )}
      <div>
        <Button
          type="button"
          autoFocus
          onClick={async () => {
            if ((await copy()) === "copied") onCopied();
          }}
        >
          <Copy />
          {t("shared.copy")}
        </Button>
      </div>
    </DialogContent>
  );
}

/**
 * The dialog's form, mounted only while the form is open, so a refusal
 * goes when it closes and an issued link is handed up once.
 *
 * The role is Member, what most invitations carry, until another is
 * chosen, and is sent from a hidden input in the form. The select
 * starts empty and shows Member as its placeholder: React resets the
 * form after its action, the select answers a reset with the value it
 * started with, and an empty one is no choice and is ignored, so a
 * refused role stays chosen.
 */
function InviteForm({
  org,
  onIssued,
}: {
  org: string;
  onIssued: (issued: Issued) => void;
}) {
  const t = useTranslator();
  // The link is handed up from the action itself, once per answer, so
  // nothing replays it on a later render.
  const [state, formAction, pending] = useActionState(
    async (previous: CreateInvitationState, form: FormData) => {
      const next = await invite(previous, form);
      if (next.status === "created") {
        onIssued({
          url: `${window.location.origin}/console/invitations/${next.token}`,
          role: form.get("role") === "admin" ? "admin" : "member",
        });
      }
      return next;
    },
    initialState,
  );
  const [chosen, setChosen] = useState<InvitedRole | "">("");
  const role: InvitedRole = chosen === "" ? "member" : chosen;

  return (
    <form action={formAction} className="flex flex-col gap-4">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="role" value={role} />
      <FormField
        label={t("admin.members.role")}
        error={state.status === "error" ? state.message : undefined}
      >
        {(control) => (
          <Select
            value={chosen}
            onValueChange={(value) => {
              // The form's reset answers with the empty default; no
              // option is empty, so that is not a choice.
              if (value !== "member" && value !== "admin") return;
              setChosen(value);
            }}
          >
            <SelectTrigger {...control} className="w-40">
              <SelectValue placeholder={roleLabel(t, "member")} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="member">{roleLabel(t, "member")}</SelectItem>
              <SelectItem value="admin">{roleLabel(t, "admin")}</SelectItem>
            </SelectContent>
          </Select>
        )}
      </FormField>
      <div>
        <Button type="submit" disabled={pending}>
          {pending ? t("admin.members.creating") : t("admin.members.create")}
        </Button>
      </div>
    </form>
  );
}
