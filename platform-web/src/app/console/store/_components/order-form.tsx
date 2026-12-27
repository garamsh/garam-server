"use client";

import Link from "next/link";
import { startTransition, useActionState, useState } from "react";

import { placeOrder, type RegistrationState } from "@/features/orgs/actions";
import type { OrderingName } from "@/features/orgs";
import { uploadFile, uploadWords } from "@/lib/upload-client";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";
import { cn } from "@garam/design/lib/class-names";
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
  const [state, place, placing] = useActionState(
    refuseUnsent(placeOrder),
    initialState,
  );
  const [sending, setSending] = useState(false);
  const [refused, setRefused] = useState<string | null>(null);
  // Each chosen file goes to the Store's upload route as its own bytes,
  // which a Server Action could not take over 1 MB, and the order is
  // placed naming the files by identifier.
  async function submit(form: HTMLFormElement) {
    const data = new FormData(form);
    const chosen = data
      .getAll("files")
      .filter(
        (entry): entry is File => entry instanceof File && entry.size > 0,
      );
    data.delete("files");
    setRefused(null);
    setSending(true);
    for (const file of chosen) {
      const sent = await uploadFile("/console/store/files", file);
      if (!sent.ok) {
        setSending(false);
        setRefused(uploadWords(t, sent, file));
        return;
      }
      const id =
        typeof sent.body === "object" && sent.body !== null && "id" in sent.body
          ? sent.body.id
          : undefined;
      if (typeof id !== "string") {
        setSending(false);
        setRefused(t("shared.upload.failed"));
        return;
      }
      data.append("file", id);
    }
    setSending(false);
    startTransition(() => place(data));
  }
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void submit(event.currentTarget);
      }}
      className="flex flex-col gap-3"
    >
      <input type="hidden" name="product" value={product} />
      <label className="flex flex-col gap-1">
        <span>{t("store.order.title")}</span>
        <Input name="title" required maxLength={200} autoComplete="off" />
      </label>
      <label className="flex flex-col gap-1">
        <span>{t("store.order.need")}</span>
        <Textarea name="request" rows={6} maxLength={131072} />
      </label>
      <label className="flex flex-col gap-1">
        <span>{t("store.order.attach")}</span>
        <Input name="files" type="file" multiple />
        <span className="text-muted-foreground">
          {t("store.order.attachHint")}
        </span>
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
        <Button type="submit" disabled={placing || sending}>
          {placing || sending
            ? t("store.order.sending")
            : t("store.order.send")}
        </Button>
      </div>
      {refused !== null ? (
        <p role="alert" className="text-destructive">
          {refused}
        </p>
      ) : (
        state.status === "error" && (
          <p role="alert" className="text-destructive">
            {state.message}
          </p>
        )
      )}
    </form>
  );
}
