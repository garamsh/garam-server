"use client";

import { useActionState, useState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Refusal } from "@garam/design/components/refusal";
import { Input } from "@garam/design/ui/input";
import { createPolicy, type CreatePolicyState } from "@/features/orgs/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";
import { PageHeader } from "../../../../../_components/page-header";
import { ConnectedPolicyEditor } from "../../_components/connected-policy-editor";
import { ConnectedTryPolicy } from "../../_components/connected-try-policy";
import type { EditorNames } from "../../_components/editor/model";
import { SaveButton } from "../../_components/editor/save-button";
import type { CreatableKind } from "../../_components/policy-actions";

const initialState: CreatePolicyState = { status: "idle" };

/**
 * Creates a policy of a kind the caller is offered and opens it. It is
 * stored as a draft, so it decides nothing until activated on its own
 * page. A refusal is said where it belongs: the name's at the name, the
 * Cedar text's at the editor. The fields are controlled, and the kind
 * is sent from a hidden input: the reset React runs after the action
 * returns a radio to its first state and keeps a hidden input as it
 * was. A role is not written here: a team's page gives one (ADR-0363).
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
    refuseUnsent(createPolicy, "shared.unsent", { at: "form" as const }),
    initialState,
  );
  const [kind, setKind] = useState<CreatableKind>(offered[0] ?? "guardrail");
  const [name, setName] = useState("");
  const at = state.status === "error" ? state.at : undefined;
  const message = state.status === "error" ? state.message : undefined;

  return (
    <form
      action={formAction}
      className="mx-auto flex w-full max-w-[1120px] flex-col gap-4"
    >
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="kind" value={kind} />
      <ConnectedPolicyEditor
        org={org}
        kind={kind}
        initialText=""
        names={names}
        error={at === "body" ? message : undefined}
        header={({ text, sentence, choices, ...save }) => (
          <>
            <div className="pb-2">
              <PageHeader
                actionsStay
                title={t("permissions.new.title")}
                description={
                  sentence ? (
                    <span className="text-[0.9375rem]">{sentence}</span>
                  ) : (
                    t("permissions.new.description")
                  )
                }
              >
                <ConnectedTryPolicy
                  org={org}
                  kind={kind}
                  // While choices are being written the text is the old
                  // one, which is not tried.
                  text={save.savable ? text : ""}
                  names={names}
                  initial={choices}
                />
                <SaveButton pending={pending} {...save} />
              </PageHeader>
            </div>
            {at === "form" && <Refusal>{message}</Refusal>}
            <div className="flex flex-wrap items-start gap-x-6 gap-y-3">
              <div className="w-80 max-w-full">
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
                    />
                  )}
                </FormField>
              </div>
              <fieldset className="flex flex-col gap-2">
                <legend className="mb-2 font-medium">
                  {t("permissions.new.kind")}
                </legend>
                <div className="flex flex-wrap items-center gap-3">
                  <div className="flex rounded-lg border p-0.5">
                    {offered.map((option) => (
                      <label
                        key={option}
                        className="flex min-h-8 cursor-pointer items-center rounded-md px-3 has-checked:bg-accent has-focus-visible:ring-2 has-focus-visible:ring-ring"
                      >
                        <input
                          type="radio"
                          name="kind-choice"
                          value={option}
                          checked={kind === option}
                          onChange={() => setKind(option)}
                          className="sr-only"
                        />
                        {t(`permissions.new.effect.${option}`)}
                      </label>
                    ))}
                  </div>
                  <span className="text-muted-foreground">
                    {t("permissions.new.order")}
                  </span>
                </div>
              </fieldset>
            </div>
          </>
        )}
      />
    </form>
  );
}
