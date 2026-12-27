"use client";

import Link from "next/link";
import { useActionState } from "react";

import { Refusal } from "@garam/design/components/refusal";
import type { IamPolicyKind } from "@/features/orgs";
import {
  createPolicyVersion,
  type CreatePolicyVersionState,
} from "@/features/orgs/actions";

import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { orgHref } from "../../../../../../_components/navigation";
import { PageHeader } from "../../../../../../_components/page-header";
import { ConnectedPolicyEditor } from "../../../_components/connected-policy-editor";
import { ConnectedTryPolicy } from "../../../_components/connected-try-policy";
import type { EditorNames } from "../../../_components/editor/model";
import { SaveButton } from "../../../_components/editor/save-button";

const initialState: CreatePolicyVersionState = { status: "idle" };

/**
 * Writes the next version of a guardrail or a permit, starting from the
 * text of the version the policy decides by. A stored version is not
 * the default, and the form says so with a link that returns to the
 * policy, where the default is moved. A refusal is the editor's error
 * when the policy service refused the text, and above it otherwise.
 * The editor controls the text, so the reset React runs after an action
 * leaves what was typed.
 */
export function NewVersionForm({
  org,
  policy,
  name,
  kind,
  startingText,
  names,
}: {
  org: string;
  policy: string;
  name: string;
  kind: Exclude<IamPolicyKind, "role-link">;
  startingText: string;
  names: EditorNames;
}) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    refuseUnsent(createPolicyVersion, "shared.unsent", { at: "form" as const }),
    initialState,
  );
  const policyHref = `${orgHref(org, "permissions")}/${policy}`;

  return (
    <form
      action={formAction}
      className="mx-auto flex w-full max-w-[1120px] flex-col gap-4"
    >
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="policy" value={policy} />
      <input type="hidden" name="kind" value={kind} />
      <ConnectedPolicyEditor
        org={org}
        kind={kind}
        initialText={startingText}
        names={names}
        error={
          state.status === "error" && state.at === "body"
            ? state.message
            : undefined
        }
        header={({ text, sentence, choices, ...save }) => (
          <>
            <div className="pb-2">
              <PageHeader
                actionsStay
                title={t("permissions.newVersion.heading", { name })}
                description={
                  sentence && (
                    <span className="text-[0.9375rem]">{sentence}</span>
                  )
                }
              >
                <ConnectedTryPolicy
                  org={org}
                  policy={policy}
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
            {state.status === "error" && state.at !== "body" && (
              <Refusal>{state.message}</Refusal>
            )}
            {state.status === "stored" && (
              <p role="status">
                {t("permissions.newVersion.stored", {
                  version: state.version,
                })}{" "}
                <Link href={policyHref} className="underline">
                  {t("permissions.newVersion.back")}
                </Link>
              </p>
            )}
          </>
        )}
      />
    </form>
  );
}
