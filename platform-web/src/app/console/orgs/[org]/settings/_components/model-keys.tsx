"use client";

import { Check } from "lucide-react";
import { useActionState } from "react";

import { FormField } from "@garam/design/components/form-field";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  deleteModelKey,
  putModelKey,
  type DeleteModelKeyState,
  type PutModelKeyState,
} from "@/features/orgs/actions";
import type { ModelKey } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";

const idle: PutModelKeyState = { status: "idle" };
const idleDelete: DeleteModelKeyState = { status: "idle" };

/**
 * The organization's model keys for the default cluster (ADR-0307).
 * A key is entered once: garam seals it for the cluster's gateway at
 * once, keeps nothing that opens it, and never shows it again, so a
 * key is replaced or deleted, never read back. Model use is the
 * organization's own and never counts toward its plan.
 */
export function ModelKeys({
  org,
  keys,
  canWrite,
}: {
  org: string;
  keys: ModelKey[];
  canWrite: boolean;
}) {
  return (
    <div className="flex max-w-2xl flex-col gap-4">
      <p className="text-muted-foreground">
        A bot on the default cluster calls its model with your
        organization&apos;s own API key, named in the bot&apos;s accounts. garam
        seals the key for the cluster&apos;s gateway the moment you enter it and
        can never open it; the bot gets only the gateway&apos;s address, never
        the key. Make a key for garam alone and set a spending limit for it with
        the provider.
      </p>
      {keys.length === 0 ? (
        <p>No model key yet.</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {keys.map((key) => (
            <li
              key={key.name}
              className="flex flex-wrap items-center justify-between gap-2 p-3"
            >
              <div className="flex flex-col">
                <span className="font-medium">{key.name}</span>
                <span className="text-muted-foreground">
                  {key.provider} · {key.allowedModels.join(", ")}
                  {key.limits.requestsPerMinute > 0 &&
                    ` · ${key.limits.requestsPerMinute} requests a minute`}
                  {key.limits.tokensPerDay > 0 &&
                    ` · ${key.limits.tokensPerDay} tokens a day`}
                </span>
              </div>
              {canWrite && <DeleteModelKey org={org} name={key.name} />}
            </li>
          ))}
        </ul>
      )}
      {canWrite && <PutModelKeyForm org={org} />}
    </div>
  );
}

function DeleteModelKey({ org, name }: { org: string; name: string }) {
  const [state, formAction, pending] = useActionState(
    deleteModelKey,
    idleDelete,
  );
  const hydrated = useHydrated();
  return (
    <form action={formAction} className="flex items-center gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="name" value={name} />
      {state.status === "error" && (
        <span role="alert" className="text-destructive">
          {state.message}
        </span>
      )}
      <Button
        type="submit"
        variant="outline"
        disabled={!hydrated || pending}
        aria-label={`Delete the model key ${name}`}
      >
        {pending ? "Deleting…" : "Delete"}
      </Button>
    </form>
  );
}

/** Enters a key, or replaces one of the same name. */
function PutModelKeyForm({ org }: { org: string }) {
  const [state, formAction, pending] = useActionState(putModelKey, idle);
  const hydrated = useHydrated();
  return (
    <form action={formAction} className="flex flex-col gap-3">
      <input type="hidden" name="org" value={org} />
      <FormField
        label="Name"
        hint="A bot names it in its accounts. A key of the same name is replaced."
        error={state.status === "error" ? state.message : undefined}
      >
        {(control) => (
          <Input {...control} name="name" required disabled={!hydrated} />
        )}
      </FormField>
      <label className="flex flex-col gap-1">
        <span>Provider</span>
        <select
          name="provider"
          defaultValue="anthropic"
          disabled={!hydrated}
          className="h-8 rounded-md border bg-background px-2"
        >
          <option value="anthropic">Anthropic</option>
          <option value="openai">OpenAI</option>
        </select>
      </label>
      <FormField
        label="API key"
        hint="Shown once, here; garam never shows it again."
      >
        {(control) => (
          <Input
            {...control}
            name="value"
            type="password"
            autoComplete="off"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <FormField
        label="Allowed models"
        hint="Separated by commas. Bots may use these models alone."
      >
        {(control) => (
          <Input
            {...control}
            name="allowedModels"
            required
            disabled={!hydrated}
          />
        )}
      </FormField>
      <div className="flex flex-wrap gap-3">
        <FormField label="Requests a minute" hint="0 is no limit.">
          {(control) => (
            <Input
              {...control}
              name="requestsPerMinute"
              type="number"
              min={0}
              defaultValue={0}
              disabled={!hydrated}
            />
          )}
        </FormField>
        <FormField label="Tokens a day" hint="0 is no limit.">
          {(control) => (
            <Input
              {...control}
              name="tokensPerDay"
              type="number"
              min={0}
              defaultValue={0}
              disabled={!hydrated}
            />
          )}
        </FormField>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={!hydrated || pending}>
          {pending ? "Sealing…" : "Save key"}
        </Button>
        {state.status === "saved" && (
          <span
            role="status"
            className="flex items-center gap-1 text-muted-foreground"
          >
            <Check aria-hidden className="size-4 text-ok" />
            {state.name} is sealed for the default cluster
          </span>
        )}
      </div>
    </form>
  );
}
