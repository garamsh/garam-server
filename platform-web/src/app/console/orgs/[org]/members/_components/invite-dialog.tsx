"use client";

import { UserPlus } from "lucide-react";
import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { SecretReveal } from "@/components/secret-reveal";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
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
import { refuseUnsent } from "@/lib/unsent-action";

import { useTranslator } from "@/lib/messages/locale-context";
import { roleLabel } from "../../../../_components/role-label";

const initialState: CreateInvitationState = { status: "idle" };

// A call garam's answer never came back from stays in the dialog
// (#1631).
const invite = refuseUnsent(createInvitation);

/** The roles an invitation can carry; owners are not invited. */
type InvitedRole = "member" | "admin";

/**
 * Invites a person: the role they join as, then the link that admits
 * them. garam sends no email, so the link is the invitation, and it is
 * a credential shown once (ADR-0103 §Patterns): it is revealed in
 * `SecretReveal` and never kept past the dialog that issued it.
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
  const [open, setOpen] = useState(defaultOpen);

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button>
          <UserPlus />
          {t("admin.members.invite")}
        </Button>
      </DialogTrigger>
      <DialogContent className="grid-cols-[minmax(0,1fr)] sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("admin.members.dialogTitle")}</DialogTitle>
          <DialogDescription>{t("admin.members.dialogBody")}</DialogDescription>
        </DialogHeader>
        <InviteForm org={org} onDone={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  );
}

/**
 * The dialog's form, mounted only while the dialog is open, so an
 * issued link and a refusal both go when it closes. The link is shown
 * in `SecretReveal`, which holds the form shut until it is kept and
 * then closes the dialog: the role cannot change under a shown link.
 *
 * The role is Member, what most invitations carry, until another is
 * chosen, and is sent from a hidden input in the form. The select
 * starts empty and shows Member as its placeholder: React resets the
 * form after its action, the select answers a reset with the value it
 * started with, and an empty one is no choice and is ignored, so a
 * refused role stays chosen.
 */
function InviteForm({ org, onDone }: { org: string; onDone: () => void }) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(invite, initialState);
  const [chosen, setChosen] = useState<InvitedRole | "">("");
  const role: InvitedRole = chosen === "" ? "member" : chosen;
  const issued =
    state.status === "created" ? { token: state.token, role } : null;

  return (
    <>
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
      <SecretReveal
        open={issued !== null}
        title={t("admin.members.linkTitle")}
        description={
          issued && t("shared.admitsAs", { role: roleLabel(t, issued.role) })
        }
        secret={
          issued
            ? `${window.location.origin}/console/invitations/${issued.token}`
            : ""
        }
        noun={t("admin.members.linkNoun")}
        onDone={onDone}
      />
    </>
  );
}
