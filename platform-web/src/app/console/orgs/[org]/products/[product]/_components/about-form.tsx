"use client";

import { useActionState } from "react";

import type { StoreKind } from "@/features/orgs";
import {
  promoteProduct,
  publishProduct,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

const initialState: RegistrationState = { status: "idle" };

/**
 * What the Store shows of the product: title, short intro, introduction
 * and cover, with the switch that shows it there. The switch needs a
 * promotion and a process (the server says so where one is missing).
 */
export function AboutForm({
  org,
  product,
  promotion,
  published,
  kinds,
}: {
  org: string;
  product: string;
  promotion: {
    title: string;
    summary: string;
    introduction: string;
    kind: string;
    durationHours: number;
  };
  published: boolean;
  /** What a product may be filed under, as the Store offers them. */
  kinds: readonly StoreKind[];
}) {
  const t = useTranslator();
  const [saved, save, saving] = useActionState(
    refuseUnsent(promoteProduct),
    initialState,
  );
  const [shown, show, showing] = useActionState(
    refuseUnsent(publishProduct),
    initialState,
  );
  return (
    <div className="flex flex-col gap-6">
      <form action={save} className="flex flex-col gap-3">
        <input type="hidden" name="org" value={org} />
        <input type="hidden" name="product" value={product} />
        <label className="flex flex-col gap-1">
          <span>{t("products.promotionTitle")}</span>
          <Input
            name="title"
            maxLength={200}
            defaultValue={promotion.title}
            autoComplete="off"
          />
        </label>
        <label className="flex flex-col gap-1">
          <span>{t("products.promotionSummary")}</span>
          <Input
            name="summary"
            maxLength={300}
            defaultValue={promotion.summary}
            autoComplete="off"
          />
        </label>
        <label className="flex flex-col gap-1">
          <span>{t("products.promotionIntro")}</span>
          <textarea
            name="introduction"
            rows={8}
            defaultValue={promotion.introduction}
            className="rounded-md border bg-background px-2 py-1"
          />
        </label>
        <label className="flex flex-col gap-1">
          <span>{t("store.kindLabel")}</span>
          <select
            name="kind"
            defaultValue={promotion.kind}
            className="h-9 rounded-md border bg-background px-2"
          >
            {kinds.map((kind) => (
              <option key={kind} value={kind}>
                {t(`store.kind.${kind}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="flex flex-col gap-1">
          <span>{t("products.promotionDuration")}</span>
          <Input
            name="durationHours"
            type="number"
            min={0}
            max={8760}
            step={1}
            defaultValue={promotion.durationHours}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span>{t("products.promotionCover")}</span>
          <input
            type="file"
            name="cover"
            accept="image/png,image/jpeg,image/webp,image/gif"
          />
        </label>
        <div className="flex items-center gap-3">
          <Button type="submit" disabled={saving}>
            {saving
              ? t("products.promotionSaving")
              : t("products.promotionSave")}
          </Button>
          {saved.status === "done" && (
            <p role="status">{t("products.promotionSaved")}</p>
          )}
          {saved.status === "error" && (
            <p role="alert" className="text-destructive">
              {saved.message}
            </p>
          )}
        </div>
      </form>
      <form action={show} className="flex flex-col gap-2">
        <input type="hidden" name="org" value={org} />
        <input type="hidden" name="product" value={product} />
        <input type="hidden" name="published" value={String(!published)} />
        <p className="text-muted-foreground">{t("products.publishNeeds")}</p>
        <div>
          <Button type="submit" variant="outline" disabled={showing}>
            {published ? t("products.unpublish") : t("products.publish")}
          </Button>
        </div>
        {shown.status === "error" && (
          <p role="alert" className="text-destructive">
            {shown.message}
          </p>
        )}
      </form>
    </div>
  );
}
