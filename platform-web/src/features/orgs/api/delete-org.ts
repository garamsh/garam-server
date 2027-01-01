"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

/**
 * What the delete control has to show: nothing yet, or a refusal. A
 * deleted organization is the list it is sent back to, and its absence
 * there is the whole of the outcome.
 */
export type DeleteOrgState =
  { status: "idle" } | { status: "error"; message: string };

const Schema = z.object({
  org: z.string().min(1),
  confirmation: z.string().min(1),
});

/**
 * The refusals worded here. After each but `org.services_busy` the person
 * reads the preview again: there the deletion goes on by itself, and the
 * organization answers no other read.
 */
const WORDED = {
  "org.changed": "settings.delete.changed",
  "org.clusters_busy": "settings.delete.busy",
  "org.services_busy": "settings.delete.servicesBusy",
} as const;

/**
 * Deletes the organization and everything it holds, its certificate
 * authority included, which nothing restores (ADR-0065). It sends the
 * confirmation the preview answered, so garam refuses to delete more
 * than the dialog showed.
 */
export async function deleteOrg(
  _state: DeleteOrgState,
  formData: FormData,
): Promise<DeleteOrgState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    confirmation: formData.get("confirmation"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the organization to delete." };
  }

  const { org, confirmation } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}?confirmation=${encodeURIComponent(confirmation)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    const code =
      error instanceof GaramApiError ? error.reason?.code : undefined;
    const worded = WORDED[code as keyof typeof WORDED];
    if (worded === undefined) return refusal(error);
    // The dialog stays open over what the preview answers now.
    if (code !== "org.services_busy") {
      revalidatePath(`/console/orgs/${org}/settings`);
    }
    return { status: "error", message: translator(await readLocale())(worded) };
  }

  revalidatePath("/console", "layout");
  redirect("/console/orgs");
}
