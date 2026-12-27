"use client";

import { Check } from "lucide-react";
import { useActionState, useState } from "react";

import { DescriptionList } from "@/components/description-list";
import { FormField } from "@garam/design/components/form-field";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  grantDelegation,
  withdrawDelegation,
  type DelegationState,
} from "@/features/orgs/actions";
import type { DelegatedOperation, Delegation } from "@/features/orgs";
import { DELEGATED_OPERATION_LABEL } from "@/lib/delegated-operations";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { ActionDialog } from "../../../../../../_components/action-dialog";

const initialState: DelegationState = { status: "idle" };

/**
 * The operations the form offers a grant, in the order it lists them,
 * each with what it lets the operator do.
 */
const OPERATIONS: readonly DelegatedOperation[] = [
  "iam:bot.create",
  "iam:bot.configure",
  "iam:bot.activate",
  "iam:bot.recover",
  "iam:bot-template.read",
  "iam:bot-template.publish",
  "iam:execution-profile.read",
  "iam:bot.execution-read",
  "iam:operator.read",
];

/** An operator a grant may name as a controller. */
export type Controller = { grn: string; name: string; identifier: string };

/**
 * The hosted operator's delegation: what it may do and for which
 * controllers, until when (ADR-0078). A grant is never edited: saving
 * ends the one shown and writes another, refused where another write
 * moved it first, and withdrawing ends the one shown and only that.
 * Controllers are named, never shown by GRN (ADR-0011). `canChange` is
 * false only where the server denied delegating, and the grant is then
 * shown alone, with nothing offered that garam would refuse.
 */
export function DelegationForm({
  org,
  operator,
  delegation,
  controllers,
  canChange = true,
}: {
  org: string;
  operator: string;
  delegation: Delegation | null;
  /** The organization's other operators, which a grant may name. */
  controllers: readonly Controller[];
  canChange?: boolean;
}) {
  const [granted, grantAction, granting] = useActionState(
    refuseUnsent(grantDelegation),
    initialState,
  );
  const hydrated = useHydrated();
  const t = useTranslator();
  // Held in state so a refused grant keeps what was chosen: React
  // resets uncontrolled fields to their defaults after the action.
  const [chosenControllers, setChosenControllers] = useState<string[]>(
    delegation?.controllers ?? [],
  );
  const [chosenOperations, setChosenOperations] = useState<string[]>(
    delegation?.operations ?? [],
  );
  const [days, setDays] = useState("7");
  const toggle = (list: string[], value: string, on: boolean) =>
    on ? [...list, value] : list.filter((item) => item !== value);
  const byGrn = new Map(controllers.map((c) => [c.grn, c]));

  return (
    <div className="flex max-w-2xl flex-col gap-6">
      {delegation === null ? (
        <p className="text-muted-foreground">{t("places.delegation.none")}</p>
      ) : (
        <DescriptionList
          items={[
            {
              term: t("places.delegation.operations"),
              description: (
                <ul className="flex flex-col gap-0.5">
                  {delegation.operations.map((operation) => (
                    <li key={operation}>
                      {t(DELEGATED_OPERATION_LABEL[operation])}
                    </li>
                  ))}
                </ul>
              ),
            },
            {
              term: t("places.delegation.controllers"),
              description: (
                <ul className="flex flex-col gap-0.5">
                  {delegation.controllers.map((grn) => (
                    <li key={grn}>
                      {byGrn.get(grn)?.name ?? (
                        <span className="text-muted-foreground">
                          {t("places.delegation.gone")}
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              ),
            },
            {
              term: t("places.delegation.expires"),
              description: <Time value={delegation.expiresAt} />,
            },
          ]}
        />
      )}
      {canChange && (
        <>
          <form action={grantAction} className="flex flex-col gap-5">
            <input type="hidden" name="org" value={org} />
            <input type="hidden" name="operator" value={operator} />
            <input
              type="hidden"
              name="expectedGrantId"
              value={delegation?.grantId ?? ""}
            />
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 font-medium">
                {t("places.delegation.controllers")}
              </legend>
              {controllers.length === 0 ? (
                <p className="text-muted-foreground">
                  {t("places.delegation.noOther")}
                </p>
              ) : (
                controllers.map((c) => (
                  <label key={c.grn} className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      name="controllers"
                      value={c.grn}
                      checked={chosenControllers.includes(c.grn)}
                      onChange={(event) =>
                        setChosenControllers((list) =>
                          toggle(list, c.grn, event.target.checked),
                        )
                      }
                      disabled={!hydrated}
                      className="size-4 accent-primary"
                    />
                    {c.name}
                    <span className="font-mono text-xs text-muted-foreground">
                      {c.identifier}
                    </span>
                  </label>
                ))
              )}
            </fieldset>
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 font-medium">
                {t("places.delegation.operations")}
              </legend>
              {OPERATIONS.map((operation) => (
                <label key={operation} className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    name="operations"
                    value={operation}
                    checked={chosenOperations.includes(operation)}
                    onChange={(event) =>
                      setChosenOperations((list) =>
                        toggle(list, operation, event.target.checked),
                      )
                    }
                    disabled={!hydrated}
                    className="size-4 accent-primary"
                  />
                  {t(DELEGATED_OPERATION_LABEL[operation])}
                </label>
              ))}
            </fieldset>
            <FormField
              label={t("places.delegation.days")}
              hint={t("places.delegation.daysHint")}
              error={granted.status === "error" ? granted.message : undefined}
              className="max-w-48"
            >
              {(control) => (
                <Input
                  {...control}
                  name="days"
                  type="number"
                  min={1}
                  max={30}
                  value={days}
                  onChange={(event) => setDays(event.target.value)}
                  disabled={!hydrated}
                />
              )}
            </FormField>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="submit"
                disabled={!hydrated || granting || controllers.length === 0}
              >
                {delegation === null
                  ? t("places.delegation.grant")
                  : t("places.delegation.replace")}
              </Button>
              {granted.status === "granted" && (
                <span
                  role="status"
                  className="flex items-center gap-1 text-muted-foreground"
                >
                  <Check aria-hidden className="size-4 text-ok" />
                  {t("places.delegation.granted")}
                </span>
              )}
            </div>
          </form>
          {delegation !== null && (
            <div className="border-t pt-4">
              <ActionDialog
                trigger={
                  <Button variant="outline" disabled={!hydrated}>
                    {t("places.delegation.withdraw")}
                  </Button>
                }
                title={t("places.delegation.withdrawTitle")}
                action={withdrawDelegation}
                initialState={initialState}
                fields={{ org, operator, grantId: delegation.grantId }}
                command={{
                  label: t("places.delegation.withdraw"),
                  consequence: t("places.delegation.withdrawConsequence"),
                }}
                confirmLabel={t("places.delegation.withdraw")}
                pendingLabel={t("places.delegation.withdrawing")}
                destructive
                done={(state) => state.status === "withdrawn"}
                outcome={() => t("places.delegation.withdrawn")}
              />
            </div>
          )}
        </>
      )}
    </div>
  );
}
