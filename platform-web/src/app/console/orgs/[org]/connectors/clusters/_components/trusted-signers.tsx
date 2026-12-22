"use client";

import { useActionState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";
import {
  deleteTrustPolicy,
  putTrustPolicy,
  type TrustPolicyWriteState,
} from "@/features/orgs/actions";
import type { TrustPolicySpec, TrustPolicyView } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import type { MessageKey } from "@/lib/messages";

const idle: TrustPolicyWriteState = { status: "idle" };

const ACCESS: Record<
  TrustPolicyView["instances"][number]["access"],
  MessageKey
> = {
  none: "settings.signers.access.none",
  read: "settings.signers.access.read",
  write: "settings.signers.access.write",
};

/**
 * The organization's trusted signers of plugins and images
 * (garam-server#45). garam hands them to each cluster whose connector
 * may write its TrustPolicy (DECL-17); a cluster whose connector may
 * only read it shows the policy its operator set (REP-13). The policy
 * is edited only while some cluster lets garam write it.
 */
export function TrustedSigners({
  org,
  view,
  canWrite,
}: {
  org: string;
  view: TrustPolicyView;
  canWrite: boolean;
}) {
  const t = useTranslator();
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <p className="text-muted-foreground">{t("settings.signers.intro")}</p>
      {view.trustPolicy ? (
        <PolicySummary policy={view.trustPolicy} />
      ) : (
        <p>{t("settings.signers.none")}</p>
      )}
      {view.instances.length > 0 && (
        <ul className="flex flex-col divide-y rounded-md border">
          {view.instances.map((instance) => (
            <li key={instance.instance} className="flex flex-col gap-1 p-3">
              <span className="font-medium">{instance.name}</span>
              <span className="text-muted-foreground">
                {t(ACCESS[instance.access])}
              </span>
              {instance.access === "read" && instance.trustPolicy && (
                <PolicySummary policy={instance.trustPolicy} />
              )}
            </li>
          ))}
        </ul>
      )}
      {view.editable && canWrite ? (
        <EditTrustPolicy org={org} policy={view.trustPolicy} />
      ) : (
        !view.editable && (
          <p className="text-muted-foreground">
            {t("settings.signers.notWritable")}
          </p>
        )
      )}
    </div>
  );
}

function PolicySummary({ policy }: { policy: TrustPolicySpec }) {
  const t = useTranslator();
  const keys =
    (policy.cosign?.publicKeys?.length ?? 0) +
    (policy.notation?.certificates?.length ?? 0);
  const identities = [
    ...(policy.cosign?.identities ?? []).map(
      (id) =>
        `${id.subject ?? id.subjectRegExp ?? ""} (${id.issuer ?? id.issuerRegExp ?? ""})`,
    ),
    ...(policy.notation?.identities ?? []),
  ];
  return (
    <div className="flex flex-col gap-1">
      <span>
        {policy.requireSignature
          ? t("settings.signers.required")
          : t("settings.signers.notRequired")}{" "}
        {t(
          policy.cosign?.trustedRoot
            ? "settings.signers.withRoot"
            : "settings.signers.withoutRoot",
          {
            keys:
              keys === 1
                ? t("settings.signers.keys.one")
                : t("settings.signers.keys.many", { count: keys }),
          },
        )}
      </span>
      {identities.length > 0 && (
        <ul className="list-disc pl-5 text-muted-foreground">
          {identities.map((identity) => (
            <li key={identity}>{identity}</li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Replaces the organization's trusted signers, or stops keeping them. */
function EditTrustPolicy({
  org,
  policy,
}: {
  org: string;
  policy: TrustPolicySpec | null;
}) {
  const [state, formAction, pending] = useActionState(putTrustPolicy, idle);
  const [cleared, clearAction, clearing] = useActionState(
    deleteTrustPolicy,
    idle,
  );
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <div className="flex flex-col gap-3">
      <form action={formAction} className="flex max-w-sm flex-col gap-3">
        <input type="hidden" name="org" value={org} />
        <FormField
          label={t("settings.signers.label")}
          hint={t("settings.signers.hint")}
          error={state.status === "error" ? state.message : undefined}
        >
          {(control) => (
            <Textarea
              {...control}
              name="policy"
              rows={10}
              required
              disabled={!hydrated}
              defaultValue={policy ? JSON.stringify(policy, null, 2) : ""}
              className="font-mono"
            />
          )}
        </FormField>
        <div className="flex items-center gap-2">
          <Button type="submit" disabled={!hydrated || pending}>
            {pending ? t("settings.saving") : t("settings.save")}
          </Button>
          {state.status === "saved" && (
            <span role="status">{t("settings.saved")}</span>
          )}
        </div>
      </form>
      {policy && (
        <form action={clearAction} className="flex items-center gap-2">
          <input type="hidden" name="org" value={org} />
          <Button
            type="submit"
            variant="outline"
            disabled={!hydrated || clearing}
          >
            {clearing
              ? t("settings.signers.clearing")
              : t("settings.signers.clear")}
          </Button>
          {cleared.status === "error" && (
            <span role="alert" className="text-destructive">
              {cleared.message}
            </span>
          )}
        </form>
      )}
    </div>
  );
}
