"use server";

import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { InvitationParser } from "./orgs";

/**
 * What the invite form has to show: nothing yet, a refusal, the token
 * a link invitation was issued under, or that a mailed one went. A
 * mailed invitation's token goes to the mailbox alone, so the form
 * never holds it (ADR-0359).
 */
export type CreateInvitationState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "created"; token: string }
  | { status: "mailed" };

// Owners are not transferable by invitation
// (platform/api/openapi.yaml). An empty address is no address: the
// invitation is handed over as a link.
const Schema = z.object({
  org: z.string().min(1),
  role: z.enum(["admin", "member"]),
  email: z
    .string()
    .trim()
    .max(254)
    .optional()
    .transform((value) => value || undefined),
});

/**
 * Creates an invitation to the org: mailed to the address the form
 * names where it names one, or else a link, whose bearer token it
 * returns.
 */
export async function createInvitation(
  _state: CreateInvitationState,
  formData: FormData,
): Promise<CreateInvitationState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    role: formData.get("role"),
    email: formData.get("email") ?? undefined,
  });
  if (!parsed.success) {
    return { status: "error", message: "Choose a role for the invitation." };
  }

  try {
    const invitation = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(parsed.data.org)}/invitations`,
      InvitationParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          role: parsed.data.role,
          email: parsed.data.email,
        } satisfies components["schemas"]["InvitationCreate"]),
      },
    );
    if (parsed.data.email !== undefined) return { status: "mailed" };
    if (invitation.token === undefined) {
      return { status: "error", message: "garam answered no invitation link." };
    }
    return { status: "created", token: invitation.token };
  } catch (error) {
    // An unreachable API is a state the form renders, not a throw: the
    // boundary would replace the form and the role chosen in it.
    return refusal(error);
  }
}
