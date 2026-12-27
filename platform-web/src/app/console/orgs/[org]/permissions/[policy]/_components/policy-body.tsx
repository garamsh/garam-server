"use client";

import { useEffect, useState } from "react";

import type { IamPolicyBody, IamPolicyKind } from "@/features/orgs";
import { layOutPolicies } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { CodePanel } from "../../_components/editor/code-panel";

/**
 * A version's body as text, for comparing two of them line by line:
 * the Cedar text of a guardrail or a permit, or a role link's four
 * facts.
 */
export function bodyText(body: IamPolicyBody): string {
  switch (body.kind) {
    case "role-link":
      return [
        `role: ${body.roleLink.role}`,
        `scope: ${body.roleLink.scope}`,
        `principal: ${body.roleLink.principal}`,
        `resource: ${body.roleLink.resource}`,
      ].join("\n");
    case "guardrail":
    case "permit":
      return body.text;
  }
}

/**
 * `texts` of one kind of policy laid out, or null until answered. A
 * role link's text is not Cedar and is given back as it is.
 */
export function useLaidOut(
  org: string,
  kind: IamPolicyKind,
  texts: string[],
): string[] | null {
  const asked = JSON.stringify([org, kind, texts]);
  const [answer, setAnswer] = useState<{ asked: string; texts: string[] }>();
  useEffect(() => {
    const [org, kind, texts] = JSON.parse(asked);
    if (kind === "role-link") return;
    let live = true;
    layOutPolicies(org, kind, texts)
      .catch(() => texts as string[])
      .then((laid) => live && setAnswer({ asked, texts: laid }));
    return () => {
      live = false;
    };
  }, [asked]);
  if (kind === "role-link") return texts;
  return answer?.asked === asked ? answer.texts : null;
}

/**
 * One version's body, read-only: Cedar text as given, or a role
 * link's role, scope, principal and resource. A new version of Cedar
 * is written in the editor, and a role link takes none.
 */
export function PolicyBody({ body }: { body: IamPolicyBody }) {
  const t = useTranslator();
  switch (body.kind) {
    case "role-link":
      return (
        <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2">
          <div className="flex flex-col">
            <dt className="text-xs text-muted-foreground">
              {t("permissions.body.role")}
            </dt>
            <dd>{t(`permissions.link.role.${body.roleLink.role}`)}</dd>
          </div>
          <div className="flex flex-col">
            <dt className="text-xs text-muted-foreground">
              {t("permissions.body.scope")}
            </dt>
            <dd>
              {t(
                body.roleLink.scope === "organization"
                  ? "permissions.body.scopeOrganization"
                  : "permissions.body.scopeTeamOrProject",
              )}
            </dd>
          </div>
          <div className="flex min-w-0 flex-col">
            <dt className="text-xs text-muted-foreground">
              {t("permissions.body.principal")}
            </dt>
            <dd className="break-all font-mono text-table">
              {body.roleLink.principal}
            </dd>
          </div>
          <div className="flex min-w-0 flex-col">
            <dt className="text-xs text-muted-foreground">
              {t("permissions.body.resource")}
            </dt>
            <dd className="break-all font-mono text-table">
              {body.roleLink.resource}
            </dd>
          </div>
        </dl>
      );
    case "guardrail":
    case "permit":
      return <CodePanel text={body.text} />;
  }
}
