"use client";

import { Plus } from "lucide-react";
import { useActionState, useState } from "react";

import { CopyId } from "@/components/copy-id";
import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";
import { Input } from "@garam/design/ui/input";
import {
  createProject,
  type CreateProjectState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

const initialState: CreateProjectState = { status: "idle" };

// A call garam's answer never came back from stays in the dialog
// (#1631).
const createProjectUnsent = refuseUnsent(createProject);

/**
 * The list's primary action: a dialog that creates a project, named by
 * whatever the person types. Only the name is asked for — the API takes
 * roles with a create and they are optional, so a field for them would
 * put a decision in front of someone who came to make a project.
 *
 * A refusal stays in the dialog, attached to the field, with the name
 * still typed. A project created closes it, and what was created is
 * said beside the button that opened it.
 */
export function CreateProjectDialog({ org }: { org: string }) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  // Controlled, so the reset React runs after the action keeps it.
  const [name, setName] = useState("");
  const [state, formAction, pending] = useActionState(
    async (previous: CreateProjectState, formData: FormData) => {
      const next = await createProjectUnsent(previous, formData);
      if (next.status === "created") {
        setOpen(false);
        setName("");
      }
      return next;
    },
    initialState,
  );

  return (
    <div className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1">
      {state.status === "created" && !open && (
        <p
          role="status"
          className="flex flex-wrap items-center gap-x-2 text-muted-foreground"
        >
          <span>{t("projects.create.created", { name: state.name })}</span>
          <CopyId value={state.identifier} label={state.name} />
        </p>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogTrigger asChild>
          <Button>
            <Plus aria-hidden />
            {t("projects.create")}
          </Button>
        </DialogTrigger>
        <DialogContent>
          <form action={formAction} className="flex flex-col gap-4">
            <DialogHeader>
              <DialogTitle>{t("projects.create.title")}</DialogTitle>
              <DialogDescription>
                {t("projects.create.description")}
              </DialogDescription>
            </DialogHeader>
            <input type="hidden" name="org" value={org} />
            <FormField
              label={t("projects.field.name")}
              error={state.status === "error" ? state.message : undefined}
            >
              {(control) => (
                <Input
                  {...control}
                  name="name"
                  required
                  autoComplete="off"
                  placeholder={t("projects.create.placeholder")}
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                />
              )}
            </FormField>
            <DialogFooter>
              <Button type="submit" disabled={pending}>
                {pending ? t("projects.create.creating") : t("projects.create")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
