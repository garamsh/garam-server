"use client";

import { useActionState } from "react";

import {
  moveProductItem,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";

const initialState: RegistrationState = { status: "idle" };

/** Where an item may go from its process: a process by id and the name shown. */
export type Onward = { id: string; name: string };

/**
 * Hands an item on to a process that follows its own, or finishes it
 * where none does. Each way on is one button; a refusal is said under
 * them.
 */
export function MoveItem({
  org,
  item,
  onward,
}: {
  org: string;
  item: string;
  onward: Onward[];
}) {
  const t = useTranslator();
  const [state, action, pending] = useActionState(
    refuseUnsent(moveProductItem),
    initialState,
  );
  return (
    <form action={action} className="flex flex-wrap gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="item" value={item} />
      {onward.length === 0 ? (
        <Button type="submit" size="sm" variant="outline" disabled={pending}>
          {t("products.finish")}
        </Button>
      ) : (
        onward.map((next) => (
          <Button
            key={next.id}
            type="submit"
            name="next"
            value={next.id}
            size="sm"
            variant="outline"
            disabled={pending}
          >
            {t("products.handOn", { name: next.name })}
          </Button>
        ))
      )}
      {state.status === "error" && (
        <p role="alert" className="w-full text-destructive">
          {state.message}
        </p>
      )}
    </form>
  );
}
