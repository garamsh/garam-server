"use client";

import Link from "next/link";
import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { createPolicy, type CreatePolicyState } from "@/features/orgs/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { orgHref } from "../../../../../_components/navigation";
import { ConnectedPolicyEditor } from "../../_components/connected-policy-editor";
import { ConnectedTryPolicy } from "../../_components/connected-try-policy";
import type { EditorNames } from "../../_components/editor/model";
import type { CreatableKind } from "../../_components/policy-actions";
import { POLICY_KIND_LABEL } from "../../_components/policy-kind";

const initialState: CreatePolicyState = { status: "idle" };

/**
 * Creates a policy of a kind the caller is offered and opens it. It is
 * stored as a draft, so it decides nothing until activated on its own
 * page. A refusal is said where it belongs: the name's at the name, the
 * Cedar text's at the editor. The fields are controlled, and the kind
 * is sent from a hidden input: the reset React runs after the action
 * returns a radio to its first state and keeps a hidden input as it
 * was. A role is not written here: the form points to the teams, whose
 * pages give one (ADR-0363).
 */
export function CreatePolicyForm({
  org,
  offered,
  names,
}: {
  org: string;
  /** The kinds the caller is not known to be denied, in order. */
  offered: readonly CreatableKind[];
  names: EditorNames;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    createPolicy,
    initialState,
  );
  const [kind, setKind] = useState<CreatableKind>(offered[0] ?? "guardrail");
  const [name, setName] = useState("");
  const at = state.status === "error" ? state.at : undefined;
  const message = state.status === "error" ? state.message : undefined;

  return (
    <form action={formAction} className="flex flex-col gap-4">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="kind" value={kind} />
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 font-medium">
          {t("permissions.new.kind")}
        </legend>
        {offered.map((option) => (
          <label
            key={option}
            className="flex items-start gap-2.5 rounded-lg border px-3 py-2.5 has-checked:border-primary"
          >
            <input
              type="radio"
              name="kind-choice"
              value={option}
              checked={kind === option}
              onChange={() => setKind(option)}
              className="mt-0.5 size-4 accent-primary"
            />
            <span className="flex flex-col gap-0.5">
              <span className="font-medium">
                {t(POLICY_KIND_LABEL[option])}
              </span>
              <span className="text-muted-foreground">
                {t(`permissions.kindNote.${option}`)}
              </span>
            </span>
          </label>
        ))}
        <p className="text-muted-foreground">
          {t("permissions.new.roleNote")}{" "}
          <Link href={orgHref(org, "teams")} className="underline">
            {t("permissions.new.roleNoteLink")}
          </Link>
        </p>
      </fieldset>
      <FormField
        label={t("permissions.new.name")}
        error={at === "name" ? message : undefined}
      >
        {(control) => (
          <Input
            {...control}
            name="name"
            required
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder={t("permissions.new.placeholder")}
            className="max-w-sm"
          />
        )}
      </FormField>
      <ConnectedPolicyEditor
        org={org}
        kind={kind}
        initialText=""
        names={names}
        error={at === "body" ? message : undefined}
        footer={({ savable, text, sentence }) => (
          <>
            {sentence && <p>{sentence}</p>}
            {at === "form" && <Refusal>{message}</Refusal>}
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={pending || !savable}>
                {pending
                  ? t("permissions.new.creating")
                  : t("permissions.create")}
              </Button>
              <ConnectedTryPolicy
                org={org}
                kind={kind}
                text={text}
                names={names}
              />
              <Button asChild variant="ghost">
                <Link href={orgHref(org, "permissions")}>
                  {t("shared.cancel")}
                </Link>
              </Button>
            </div>
          </>
        )}
      />
    </form>
  );
}
