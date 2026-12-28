"use client";

import { Check, Copy } from "lucide-react";

import { Button } from "@garam/design/ui/button";
import { SecretReveal } from "@/components/secret-reveal";
import { Time } from "@/components/time";
import type { InstanceConnection } from "@/features/orgs/actions";
import { useCopy } from "@garam/design/hooks/use-copy";
import { useTranslator } from "@/lib/messages/locale-context";
import { withSlot } from "@/lib/messages/slot";

/**
 * The registration token an instance is created or reissued with,
 * shown once (ADR-0192 decision 1). garam keeps its hash alone, so the
 * caller holds the token in the state the action returned and nowhere
 * else, and this dialog holds the page shut until it was kept.
 *
 * Under it is where the connector reaches garam, the rest of what a
 * cluster's chart is given (garam#2996), or, where garam names none,
 * who to ask for it.
 */
export function RegistrationToken({
  name,
  token,
  expiresAt,
  connection,
  onDone,
}: {
  name: string;
  token: string | null;
  expiresAt?: string;
  connection?: InstanceConnection;
  onDone: () => void;
}) {
  const t = useTranslator();
  return (
    <SecretReveal
      open={token !== null}
      title={t("apps.token.title")}
      description={withSlot(
        t("apps.token.registers", { name, when: "{when}" }),
        "when",
        expiresAt ? <Time value={expiresAt} /> : t("apps.token.soon"),
      )}
      secret={token ?? ""}
      noun={t("apps.token.noun")}
      details={<Connection connection={connection} />}
      onDone={onDone}
    />
  );
}

/**
 * The values a cluster's `garam-connector` chart takes beside the
 * token, each named by the chart value it goes in. None is secret.
 */
function Connection({ connection }: { connection?: InstanceConnection }) {
  const t = useTranslator();
  if (!connection) {
    return (
      <p className="text-sm text-muted-foreground">
        {t("apps.token.noConnection")}
      </p>
    );
  }
  return (
    <section
      aria-label={t("apps.token.connection")}
      className="flex flex-col gap-2 text-sm"
    >
      <p className="text-muted-foreground">{t("apps.token.alsoNeeds")}</p>
      <dl className="flex flex-col gap-2">
        <Value
          label={t("apps.token.url")}
          hint={t("apps.token.urlHint")}
          value={connection.url}
        />
        <Value
          label={t("apps.token.origin")}
          hint={t("apps.token.originHint")}
          value={connection.machineOrigin}
        />
        <Value
          label={t("apps.token.root")}
          hint={t("apps.token.rootHint")}
          value={connection.rootCertificate}
          block
        />
      </dl>
    </section>
  );
}

function Value({
  label,
  hint,
  value,
  block,
}: {
  label: string;
  hint: string;
  value: string;
  block?: boolean;
}) {
  const t = useTranslator();
  const { outcome, copy } = useCopy(value);
  return (
    <div className="flex flex-col gap-1">
      <dt className="flex items-center gap-2">
        <span className="font-medium">{label}</span>
        <span className="text-xs text-muted-foreground">{hint}</span>
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={t("shared.copyLabel", { label: label.toLowerCase() })}
          onClick={copy}
        >
          {outcome === "copied" ? <Check className="text-ok" /> : <Copy />}
        </Button>
      </dt>
      <dd>
        {block ? (
          <pre className="max-h-32 overflow-auto rounded-lg border bg-muted px-3 py-2 font-mono text-xs whitespace-pre select-all">
            {value}
          </pre>
        ) : (
          <code className="font-mono text-xs break-all select-all">
            {value}
          </code>
        )}
      </dd>
    </div>
  );
}
