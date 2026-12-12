"use client";

import Link from "next/link";
import { useActionState, useState } from "react";

import { placeOrder, type RegistrationState } from "@/features/orgs/actions";
import type { OrderingName } from "@/features/orgs";
import { useTranslator } from "@/lib/messages/locale-context";
import { cn } from "@garam/design/lib/utils";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Textarea } from "@garam/design/ui/textarea";

const initialState: RegistrationState = { status: "idle" };

/**
 * The order form of mockup 9: what is needed, in whose name, and the
 * note that nothing is paid. Placing it opens the order.
 */
export function OrderForm({
  product,
  names,
  namesFailed,
}: {
  product: string;
  names: readonly OrderingName[];
  namesFailed: boolean;
}) {
  const t = useTranslator();
  const [as, setAs] = useState("me");
  const [state, place, placing] = useActionState(placeOrder, initialState);
  return (
    <form action={place} className="flex flex-col gap-3">
      <input type="hidden" name="product" value={product} />
      <label className="flex flex-col gap-1">
        <span>{t("store.order.title")}</span>
        <Input name="title" required maxLength={200} autoComplete="off" />
      </label>
      <label className="flex flex-col gap-1">
        <span>{t("store.order.need")}</span>
        <Textarea name="request" rows={6} maxLength={131072} />
      </label>
      <div className="flex flex-col gap-1">
        <span id="order-as">{t("store.order.as")}</span>
        <input type="hidden" name="as" value={as} />
        <div
          role="radiogroup"
          aria-labelledby="order-as"
          className="flex flex-wrap gap-2"
        >
          {[
            { value: "me", label: t("store.order.you") },
            ...names.map((name) => ({
              value: `${name.kind}:${name.subject}`,
              label:
                name.kind === "bot"
                  ? t("store.order.bot", { name: name.name })
                  : t("store.order.for.organization", { name: name.name }),
            })),
          ].map((choice) => (
            <button
              key={choice.value}
              type="button"
              role="radio"
              aria-checked={as === choice.value}
              onClick={() => setAs(choice.value)}
              className={cn(
                "h-8 rounded-full border px-3 text-sm",
                as === choice.value
                  ? "border-primary bg-primary text-primary-foreground"
                  : "bg-background hover:bg-accent",
              )}
            >
              {choice.label}
            </button>
          ))}
        </div>
        {namesFailed && (
          <p role="alert" className="text-destructive">
            {t("store.order.namesFailed")}
          </p>
        )}
      </div>
      <p className="text-muted-foreground">{t("store.order.free")}</p>
      <div className="flex items-center gap-3">
        <Button asChild variant="ghost">
          <Link href="/console/store">{t("store.order.cancel")}</Link>
        </Button>
        <Button type="submit" disabled={placing}>
          {placing ? t("store.order.sending") : t("store.order.send")}
        </Button>
      </div>
      {state.status === "error" && (
        <p role="alert" className="text-destructive">
          {state.message}
        </p>
      )}
    </form>
  );
}
