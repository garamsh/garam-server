"use client";

import Link from "next/link";
import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import type { IamPolicyKind, RoleLinkChoices } from "@/features/orgs";
import { createPolicy, type CreatePolicyState } from "@/features/orgs/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { orgHref } from "../../../../../_components/navigation";
import { CedarEditor } from "../../_components/cedar-editor";
import { POLICY_KIND_LABEL } from "../../_components/policy-kind";
import { RoleLinkFields } from "./role-link-fields";

const initialState: CreatePolicyState = { status: "idle" };

/**
 * Creates a policy of a kind the caller is offered and opens it. It is
 * stored as a draft, so it decides nothing until activated on its own
 * page. A refusal is said where it belongs: the name's at the name, the
 * Cedar text's at the editor, a role link's above the buttons.
 * The fields are controlled, and the role form's choices, the kind and
 * the scope are sent from hidden inputs: the reset React runs after the
 * action returns a radio to its first state and keeps a hidden input as
 * it was.
 */
export function CreatePolicyForm({
  org,
  orgGrn,
  offered,
  choices,
}: {
  org: string;
  orgGrn: string;
  /** The kinds the caller is not known to be denied, in order. */
  offered: readonly IamPolicyKind[];
  choices: RoleLinkChoices;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    createPolicy,
    initialState,
  );
  const [kind, setKind] = useState<IamPolicyKind>(offered[0] ?? "guardrail");
  const [name, setName] = useState("");
  const [text, setText] = useState("");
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
      {kind === "role-link" ? (
        <>
          <RoleLinkFields orgGrn={orgGrn} choices={choices} />
          {at === "body" && <Refusal>{message}</Refusal>}
        </>
      ) : (
        <CedarEditor
          value={text}
          onChange={setText}
          error={at === "body" ? message : undefined}
        />
      )}
      {at === "form" && <Refusal>{message}</Refusal>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={pending}>
          {pending ? t("permissions.new.creating") : t("permissions.create")}
        </Button>
        <Button asChild variant="ghost">
          <Link href={orgHref(org, "permissions")}>{t("shared.cancel")}</Link>
        </Button>
      </div>
    </form>
  );
}
