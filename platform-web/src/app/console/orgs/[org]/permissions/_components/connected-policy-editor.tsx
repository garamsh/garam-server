"use client";

import { useCallback } from "react";

import { checkPolicy } from "@/features/orgs/actions";

import { PolicyEditor } from "./editor/policy-editor";
import type { PolicyDraft } from "./editor/model";

type EditorProps = Omit<React.ComponentProps<typeof PolicyEditor>, "check">;

/** The editor, with its check asked of this organization. */
export function ConnectedPolicyEditor({
  org,
  ...editor
}: EditorProps & { org: string }) {
  const check = useCallback(
    (kind: string, draft: PolicyDraft) =>
      checkPolicy(org, {
        kind: kind as "permit" | "guardrail",
        ...draft,
      }),
    [org],
  );
  return <PolicyEditor {...editor} check={check} />;
}
