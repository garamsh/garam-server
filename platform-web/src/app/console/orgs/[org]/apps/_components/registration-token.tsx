"use client";

import { Check, Copy } from "lucide-react";

import { Button } from "@garam/design/ui/button";
import { SecretReveal } from "@/components/secret-reveal";
import { Time } from "@/components/time";
import type { InstanceConnection } from "@/features/orgs/actions";
import { useCopy } from "@/hooks/use-copy";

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
  return (
    <SecretReveal
      open={token !== null}
      title="Registration token"
      description={
        <>
          Registers {name} once, and stops working{" "}
          {expiresAt ? <Time value={expiresAt} /> : "soon"}. Hand it to the
          connector now: garam keeps no copy to show again.
        </>
      }
      secret={token ?? ""}
      noun="registration token"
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
  if (!connection) {
    return (
      <p className="text-sm text-muted-foreground">
        This garam names no connection URL or root certificate for a connector.
        Ask whoever runs it for both.
      </p>
    );
  }
  return (
    <section aria-label="Connection" className="flex flex-col gap-2 text-sm">
      <p className="text-muted-foreground">
        The connector also needs these. None of them is secret.
      </p>
      <dl className="flex flex-col gap-2">
        <Value
          label="Connection URL"
          hint="connector.garamURL and connector.garamMachine.url"
          value={connection.url}
        />
        <Value
          label="Machine origin"
          hint="connector.garamMachine.origin"
          value={connection.machineOrigin}
        />
        <Value
          label="Root certificate"
          hint="the ConfigMap connector.garamRoot names, under ca.crt"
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
          aria-label={`Copy ${label.toLowerCase()}`}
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
