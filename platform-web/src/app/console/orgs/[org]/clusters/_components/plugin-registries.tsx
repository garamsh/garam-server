"use client";

import { Check } from "lucide-react";
import { useActionState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Badge } from "@garam/design/ui/badge";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  deletePluginRegistryCredential,
  putPluginRegistryCredential,
  type DeletePluginRegistryCredentialState,
  type PutPluginRegistryCredentialState,
} from "@/features/orgs/actions";
import type { PluginRegistryCredential } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

const idle: PutPluginRegistryCredentialState = { status: "idle" };
const idleDelete: DeletePluginRegistryCredentialState = { status: "idle" };

// The list of hosts the host field offers, by its id.
const HOSTS_ID = "plugin-registry-hosts";

/**
 * The registries the organization's plugins are read from, and whether
 * a credential is set for each (garam-server ADR 0335). A credential is
 * entered once: garam seals it at once and never answers it, so it is
 * replaced or removed, never read back, and the form keeps nothing of
 * what was typed once it is sent.
 */
export function PluginRegistries({
  org,
  registries,
  canWrite,
}: {
  org: string;
  registries: PluginRegistryCredential[];
  canWrite: boolean;
}) {
  const t = useTranslator();
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <p className="text-muted-foreground">
        {t("pluginRegistries.description")}
      </p>
      {registries.length === 0 ? (
        <p>{t("pluginRegistries.none")}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {registries.map((registry) => (
            <li
              key={registry.host}
              className="flex flex-wrap items-center justify-between gap-2 p-3"
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium">{registry.host}</span>
                <Badge variant={registry.set ? "default" : "secondary"}>
                  {registry.set
                    ? t("pluginRegistries.set")
                    : t("pluginRegistries.notSet")}
                </Badge>
              </div>
              {canWrite && registry.set && (
                <RemoveCredential org={org} host={registry.host} />
              )}
            </li>
          ))}
        </ul>
      )}
      {canWrite && (
        <PutCredentialForm
          org={org}
          hosts={registries.map((registry) => registry.host)}
        />
      )}
    </div>
  );
}

function RemoveCredential({ org, host }: { org: string; host: string }) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    deletePluginRegistryCredential,
    idleDelete,
  );
  const hydrated = useHydrated();
  return (
    <form action={formAction} className="flex items-center gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="host" value={host} />
      {state.status === "error" && (
        <span role="alert" className="text-destructive">
          {state.message}
        </span>
      )}
      <Button
        type="submit"
        variant="outline"
        disabled={!hydrated || pending}
        aria-label={t("pluginRegistries.removeLabel", { host })}
      >
        {pending
          ? t("pluginRegistries.removing")
          : t("pluginRegistries.remove")}
      </Button>
    </form>
  );
}

/** Sets a registry's credential, or replaces the one it has. */
function PutCredentialForm({ org, hosts }: { org: string; hosts: string[] }) {
  const t = useTranslator();
  const [state, formAction, pending] = useActionState(
    putPluginRegistryCredential,
    idle,
  );
  const hydrated = useHydrated();
  const error =
    state.status === "invalid"
      ? t("pluginRegistries.invalid")
      : state.status === "error"
        ? state.message
        : undefined;
  return (
    <form action={formAction} className="flex max-w-sm flex-col gap-3">
      <h3 className="font-medium">{t("pluginRegistries.formTitle")}</h3>
      <input type="hidden" name="org" value={org} />
      <FormField
        label={t("pluginRegistries.host")}
        hint={t("pluginRegistries.hostHint")}
        error={error}
      >
        {(control) => (
          <Input
            {...control}
            name="host"
            list={HOSTS_ID}
            autoComplete="off"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <datalist id={HOSTS_ID}>
        {hosts.map((host) => (
          <option key={host} value={host} />
        ))}
      </datalist>
      <FormField
        label={t("pluginRegistries.username")}
        hint={t("pluginRegistries.usernameHint")}
      >
        {(control) => (
          <Input
            {...control}
            name="username"
            autoComplete="off"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <FormField
        label={t("pluginRegistries.password")}
        hint={t("pluginRegistries.passwordHint")}
      >
        {(control) => (
          <Input
            {...control}
            name="password"
            type="password"
            autoComplete="off"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={!hydrated || pending}>
          {pending ? t("pluginRegistries.saving") : t("pluginRegistries.save")}
        </Button>
        {state.status === "saved" && (
          <span
            role="status"
            className="flex items-center gap-1 text-muted-foreground"
          >
            <Check aria-hidden className="size-4 text-ok" />
            {t("pluginRegistries.saved", { host: state.host })}
          </span>
        )}
      </div>
    </form>
  );
}
