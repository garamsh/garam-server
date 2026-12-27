"use client";

import { Paperclip, X } from "lucide-react";
import { useRouter } from "next/navigation";
import { useActionState, useState } from "react";

import {
  removeOrderResult,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { OrderFile } from "@/features/orgs";
import { sizeText } from "@/lib/file-size";
import { uploadFile, uploadWords } from "@/lib/upload-client";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";

const initialState: RegistrationState = { status: "idle" };

function RemoveResult({
  org,
  order,
  file,
}: {
  org: string;
  order: string;
  file: OrderFile;
}) {
  const t = useTranslator();
  const [state, remove, removing] = useActionState(
    refuseUnsent(removeOrderResult),
    initialState,
  );
  return (
    <form action={remove} className="inline-flex items-center gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="order" value={order} />
      <input type="hidden" name="file" value={file.id} />
      <Button
        type="submit"
        variant="ghost"
        size="sm"
        disabled={removing}
        aria-label={t("products.orders.removeResult", { name: file.name })}
      >
        <X aria-hidden className="size-4" />
      </Button>
      {state.status === "error" && (
        <span role="alert" className="text-destructive">
          {state.message}
        </span>
      )}
    </form>
  );
}

/**
 * The files of a received order: what the orderer attached, and the
 * results the maker handed over, which the maker may add to and take
 * back while the order is not withdrawn.
 */
export function ResultFiles({
  org,
  product,
  order,
  files,
  withdrawn,
}: {
  org: string;
  product: string;
  order: string;
  files: readonly OrderFile[];
  withdrawn: boolean;
}) {
  const t = useTranslator();
  const router = useRouter();
  const [adding, setAdding] = useState(false);
  const [refused, setRefused] = useState<string | null>(null);
  // The file goes to the order's own route as its bytes: a Server Action
  // reads at most 1 MB, and a result is up to 8 MiB.
  async function add(form: HTMLFormElement) {
    const chosen = new FormData(form).get("file");
    if (!(chosen instanceof File) || chosen.size === 0) return;
    setAdding(true);
    setRefused(null);
    const sent = await uploadFile(`${base}`, chosen);
    setAdding(false);
    if (!sent.ok) {
      setRefused(uploadWords(t, sent, chosen));
      return;
    }
    form.reset();
    router.refresh();
  }
  const base = `/console/orgs/${org}/products/${product}/orders/${order}/files`;
  const list = (role: OrderFile["role"], removable: boolean) =>
    files
      .filter((file) => file.role === role)
      .map((file) => (
        <li key={file.id} className="flex items-center gap-2">
          <a
            href={`${base}/${encodeURIComponent(file.id)}`}
            download
            className="inline-flex items-center gap-2 underline-offset-4 hover:underline"
          >
            <Paperclip aria-hidden className="size-4" />
            <span className="wrap-anywhere">{file.name}</span>
            <span className="text-muted-foreground">
              {sizeText(t, file.size)}
            </span>
          </a>
          {removable && !withdrawn && (
            <RemoveResult org={org} order={order} file={file} />
          )}
        </li>
      ));
  const attached = list("attachment", false);
  const results = list("result", true);
  return (
    <section className="flex flex-col gap-2">
      <h2 className="font-medium">{t("products.orders.files")}</h2>
      {attached.length > 0 && (
        <>
          <h3 className="text-muted-foreground">
            {t("products.orders.attached")}
          </h3>
          <ul className="flex flex-col gap-1">{attached}</ul>
        </>
      )}
      {results.length > 0 && (
        <>
          <h3 className="text-muted-foreground">
            {t("products.orders.resultFiles")}
          </h3>
          <ul className="flex flex-col gap-1">{results}</ul>
        </>
      )}
      {!withdrawn && (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void add(event.currentTarget);
          }}
          className="flex flex-wrap items-center gap-2"
        >
          <input
            type="file"
            name="file"
            required
            aria-label={t("products.orders.addResult")}
          />
          <Button type="submit" variant="outline" size="sm" disabled={adding}>
            {adding
              ? t("products.orders.addingResult")
              : t("products.orders.addResultSend")}
          </Button>
          {refused !== null && (
            <p role="alert" className="text-destructive">
              {refused}
            </p>
          )}
        </form>
      )}
    </section>
  );
}
